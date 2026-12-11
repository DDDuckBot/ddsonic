# MusicBrainz resolver and Cover Art Archive

`internal/musicbrainz` resolves a track to MusicBrainz identifiers and fetches a release's front cover from the Cover Art Archive. Track Info's lookup (`ui/model/metadata_lookup_ddsonic.go`) uses it. **The app sends nothing unless metadata enrichment is on**, through `metadata_enrichment = true` in `config.toml` or **Library → Settings → Metadata & Lyrics → Metadata Enrichment**, and it is off by default (see [Production wiring](#production-wiring) and [Turning it on and off](#turning-it-on-and-off)). The package itself has no default service hosts: `main` names them. Its tests, and every other offline test, use only local `httptest` servers, in-process fakes and synthetic fixtures; the one test that reaches the real services is the [qualification probe](#qualification-probe), skipped unless it is asked for.

`plan.md` lists "No automatic metadata correction or MusicBrainz enrichment" as a non-goal "until explicitly scheduled". This work was scheduled (#297). It corrects nothing: source tags and provider metadata are never changed, and nothing is written to them or to disk.

## Interface

```go
c, err := musicbrainz.New(musicbrainz.Config{
	BaseURL:         "<MusicBrainz web service root, …/ws/2>",
	CoverArtBaseURL: "<Cover Art Archive root>", // empty: no cover art
	Gate:            sharedGate,                 // one per service, shared by every Client
})
res, err := c.Resolve(ctx, musicbrainz.Query{Source: "local", Artist: a, Title: t, Album: al, RecordingID: id1, ReleaseID: id2})
img, err := c.FrontCover(ctx, res.Release) // res.Release is nil unless verified
```

`Config` also takes an injected `Transport` (an `http.RoundTripper`), `UserAgent`, `CoverArtGate`, `RequestTimeout`, `MaxResponseBytes`, `MaxImageBytes`, `DisabledSources` and a `Now` clock.

## Lookup session

A `Session` sits between a player and the resolver. It follows the track that is playing now, one identity at a time:

```go
s, err := musicbrainz.NewSession(musicbrainz.SessionConfig{
	Resolver: client,         // anything with Resolve; *Client is one
	Deliver:  func(r musicbrainz.Result) { go prog.Send(lookupMsg{r}) }, // never blocks
	Enabled:  optedIn,        // func() bool, required: the user's opt-in
	// MaxEntries: 256 by default
})
s.Request(q) // the track changed: q is now the latest identity
s.Stop()     // a station or track with no identity, or before a new playback of the same q
s.Close()    // cancel, deliver nothing more, wait for goroutines

// On the UI event loop:
case lookupMsg:
	if !s.Admit(msg.r) { // superseded, opted out or closed: drop it
		break
	}
	// show msg.r
```

- **Latest identity only.** `Request` with a new `Query` cancels the request in flight, and `Stop` cancels it and forgets the identity. An answer is delivered only if, when it arrives, its request is still the latest one. A late answer for a track the player has left, including a cancelled request that answers anyway, is dropped: neither delivered nor cached. That also holds when the player returns to the same track.
- **Query is not playback.** A `Query` is track metadata. The same `Query` can belong to two playbacks, such as a repeat, a restart or another station playing the same track. On every new playback the caller calls `Stop` and then `Request`, even if the `Query` is unchanged, so `Admit` refuses Results from the earlier playback.
- **Duplicates.** Opted in, `Request` for the identity already in flight starts nothing new.
- **Opt-in.** `Enabled` is checked before anything is sent, when an answer arrives, and at `Admit`. `Request` while opted out sends nothing, acts as `Stop` and empties the cache, even for the identity already in flight. Turning the setting off doesn't empty the cache by itself, so the caller also calls `Request` (or `Stop` and `Request`) when the user opts out.
- **Admission.** Each `Result` carries an opaque marker of the request that produced it. The caller's event loop calls `s.Admit(result)` before showing it, for cache hits too. `Admit` is true only if that request is still the latest one, the user is opted in, and the Session is open. Comparing `result.Query` with the current identity is not enough: after A→B→A, a queued `Result` from the first A has the current `Query` but a superseded request.
- **Cache.** Answers with no error, including tracks that don't resolve (`no-match`, `ambiguous`, `not-found`, …), are definitive. A definitive answer is cached only when `Admit` admits it, so an answer to a superseded request, or to one made before an opt-out, never fills or overwrites the cache. Entries are kept in memory for the Session's lifetime, at most `MaxEntries` of them, least recently used first out. The key is the exact `Query`: a different album, version title or source is a different identity. A later `Request` for that `Query` is answered from memory through `Deliver`. A `Result` with a non-nil `Err` (network, service, rate limit) is retryable. It is delivered but not cached, so the next `Request` for that identity asks again, still spaced by the `Gate`.
- **Delivery and Close.** `Deliver` runs on the Session's goroutine, never with its lock held, and that includes cache hits. `Close` waits for the Resolver to return and for any `Deliver` call already running. `*Client` returns promptly once cancelled; a Resolver that ignores its context delays `Close`. So `Deliver` must hand the `Result` off without blocking on its consumer and must never call `Close`. In the TUI, Bubble Tea's `prog.Send` blocks until the event loop reads the message. If `Deliver` called it directly and the event loop called `Close`, both would wait forever. Use `go prog.Send(msg)`, as `main.go` does for other messages, or another non-blocking hand-off. A `Deliver` accepted just before a transition can still run after it, which is why the check that counts is `Admit` on the event loop, not one inside `Deliver`.

Nothing is written to disk. The Session never retains identities after `Close`, and doesn't record which tracks were played.

## How a track resolves

`Resolve` returns a `Resolution`:
- `Match` is how far it got: `none`, `recording` (the recording is known but its release is not), or `release` (a verified release).
- `Reason` says why it stopped short.
- `Candidates` counts the search's exact matches.
- `FetchedAt` records when the answer was obtained.

A track that doesn't resolve is not an error. Errors are reserved for network and service failures.

1. **Disabled source.** If `Query.Source` is disabled (by default, `spotify`), nothing is sent: `source-disabled`.
2. **Known IDs first.** This step is resolver capability that the app does not use: Track Info's queries carry no IDs, so the app always goes to step 3. A Local file's own release ID is read but never sent ([Local artwork](#local-artwork)). Only the [qualification probe](#qualification-probe) sends known IDs. A malformed ID is never sent (`invalid-id`). A 404 gives `not-found`. If the service answers with a different ID (a merged entity), the result is `stale-id`, because the source's ID no longer names what it named. A bad source ID ends resolution and does not fall back to a text search, so a wrong tag is reported instead of being papered over.
   - A known **release ID** that the service confirms is a verified release. A known recording ID given alongside it is looked up as well.
   - A known **recording ID** verifies a release only through the source's album, as described below.
3. **Otherwise, artist and title search.** Both are required (`missing-input`). The search asks for at most 25 candidates. A candidate counts only if its title and artist match exactly after formatting is folded:
   - Folded: Unicode compatibility forms, case, typographic quotes and dashes, whitespace.
   - Not folded: accents, words, `&`/`and`, or suffixes. `Song - 2011 Remaster` and `Song (Live)` are different titles.
   - The artist can match the displayed credit, the credited name, the artist's name or sort name (`Band, The`), or an alias when the reply includes aliases.
   - One exact candidate resolves the recording.
   - Several candidates (duplicates, or a studio and a live recording) are `ambiguous` unless the source's album picks out exactly one.
   - A lone candidate whose disambiguation marks a version that the source title doesn't name (live, remaster, demo, remix, …) is a `version-conflict`, again unless the album picks it out.
4. **Release verification by album.** Exactly one of the recording's releases must have the album's title. With no album the result is `release-unknown`. With no matching release it is `release-no-match`. If several releases match (for example, editions sharing a title), it is `release-ambiguous`, and the recording stays resolved without a release. A compilation is verified only when the album names it.

`VerifiedRelease` can only be constructed inside the package. `FrontCover` takes only a `VerifiedRelease`, so **uncertain art is none**: a recording-level, ambiguous or failed resolution never fetches art.

## Cover Art Archive

`FrontCover` asks for `<CoverArtBaseURL>/release/<verified release ID>/front-500`. It follows at most 5 redirects, the way the archive redirects to its image host, and refuses any redirect from https to http. It requires an `image/*` reply of at most 10 MB, the same bound `artwork/` uses. It returns the bytes and the content type. A 404 is `ErrNoFrontCover`. `ReleaseGroupFrontCover` does the same for a [verified album](#album-resolution-for-representative-art) at `<CoverArtBaseURL>/release-group/<verified release group ID>/front-500`, the cover the archive chooses to represent the release group. Back covers and other images are out of scope.

## Album resolution for representative art

`ResolveAlbum` identifies the album (MusicBrainz release group) that a track is on, so the album's representative cover can stand for the track without naming a pressing, remaster or edition. The app calls it for a [live station's album cover](#station-album-cover) in Track Info (#38) and, by recording ID only, for a [Local track's album cover](#local-artwork) (Final Feathers). The text lookup is unchanged, and `Resolve` never sets `ReleaseGroup`.

```go
res, err := c.ResolveAlbum(ctx, musicbrainz.Query{Source: "radio", Artist: a, Title: t, Album: al})
img, err := c.ReleaseGroupFrontCover(ctx, res.ReleaseGroup) // res.ReleaseGroup is nil unless verified
s, err := musicbrainz.NewSession(musicbrainz.SessionConfig{Resolver: c.AlbumResolver(), /* … */}) // its own Session
```

It uses the `Client`'s disabled sources, ID rules, [formatting folds](#how-a-track-resolves), gate, timeouts and size bounds. `AlbumResolver` lets a `Session` follow album lookups with the usual identity, admission and cache rules; it needs its own `Session`, because a `Session`'s cache is keyed by `Query` alone. The evidence it accepts:

- **Release ID.** A release the service confirms names its own release group (`Match: release`, with `Release` and `ReleaseGroup`). A recording ID given with it must be listed on that release (`unassociated` otherwise), as in `Resolve`. A release-group ID given with it must be the release's group (`unassociated` otherwise).
- **Release-group ID.** `release-group/<id>`, confirmed as itself (`not-found`, or `stale-id` for a merged ID), names that group (`Match: release-group`). Both ID paths are definitive (`Resolution.Definitive`): the source's own album identity, not a match.
- **Recording ID without an album: the representative album.** One browse, `release?recording=<id>&inc=release-groups&limit=100`, with no further page. The reply must hold every release (its `release-count` present and no larger than the releases returned; `release-incomplete` otherwise). Exactly one original studio album (primary type Album, no secondary type, not Various Artists) is the album: alone (editions of one album), or when every other group is an appearance: a compilation (or Various Artists), a single or an EP. A sole group of any other type (a single, an EP, a compilation, a live, remix or other album, or one of unknown type) gives `no-studio-album`: being the only group promotes nothing. Two studio albums, a live, soundtrack, remix or other album beside one, a group of unknown type, or only appearances give `release-ambiguous`; a group with a malformed ID gives `group-unknown`. This is the owner's representative album convention (#38): the album whose art stands for the recording, not the edition a station plays.
- **Recording ID with an album.** The recording's release list must be complete (`release-incomplete` otherwise). Every release in it, or every release titled `Album` when an album is given, must be in the same release group. Editions of one album agree, so they give that album. An album and a compilation do not (`release-ambiguous`), unless the album names one of them. No release with that title gives `release-no-match`. `Match` stays `recording`.
- **Artist, title and album, all three.** Artist and title alone are `missing-input` here and send nothing: their album comes from the recording `Resolve`'s search identified (`Resolution.RepresentativeRecording`), as a recording ID above, so the search is never sent twice. Two searches, each through the gate:
  1. `release-group?query=releasegroup:"<album>" AND artist:"<artist>"`. The reply must hold every match: if its `count` is missing or larger than the groups it returned, the result is `search-incomplete`. Among the groups whose title is the album (exact after folding), every group the artist could be on is a candidate (`Candidates` counts them):
     - credited to the artist exactly;
     - credited more widely with the artist among the names, such as a composer with orchestra and conductor, or `Artist & Guest`;
     - credited to a name that the station's artist line itself names, such as a composer-only group when the line gives composer and performers;
     - any compilation, or a group credited to Various Artists, since it may hold the artist's track under the same title;
     - a group with a malformed ID, which still competes but can never be the answer (`group-unknown` when it is the only one).

     Groups told apart only by their disambiguation (a re-recording, another session) compete like any other. No candidate gives `no-match`, and several give `ambiguous`. A lone candidate must be credited to the artist exactly, and otherwise gives `no-match`. In each of these cases the second search is not sent. Another artist's non-compilation album with the same title (a tribute, say) does not compete.
  2. `recording?query=recording:"<title>" AND artist:"<artist>" AND rgid:<group>`. A recording with that exact title, credited to that artist, must list a release in the group. If one does, the result is `Match: release-group`. If none does, it is `not-on-album`. No single recording or release is claimed.

What this rules out:

- **No guessed edition.** A release group stands for all its editions, so an edition is never chosen. A release title shared by two release groups is ambiguous.
- **No first, popular or arbitrary result.** Score and order are ignored. Uniqueness is decided among the exact matches of a complete reply.
- **No conflation of a work with a recording.** For classical and jazz, an album title by a composer or leader often names several release groups (different performers or sessions, credited to the composer alone or with the performers), and that is `ambiguous`. A performer credit that names one album resolves. A composer named as the artist does not match a recording credited to its performers (`not-on-album`). A same-title group credited only to people the station line does not name (the composer, when the line gives only performers) cannot be connected to the line and does not compete. This is a known limit of text evidence.
- **Fallback.** Every other outcome has no `ReleaseGroup`, and the caller shows station artwork or nothing.

Its requests are the album and the track title with the artist to MusicBrainz, and the release group ID to the Cover Art Archive. [Data transmission](#data-transmission) and the Settings question say so.

## Bounds, identity, rate

- Every request carries `User-Agent: ddsonic/<version> (<project URL>)` (`appmeta.UserAgent`), which is the descriptive application identity MusicBrainz asks for. MusicBrainz requests also send `Accept: application/json`.
- **Rate:** a `Gate` spaces requests to one service at least `interval` apart, across every goroutine and `Client` sharing it. The default is one request per second, as MusicBrainz asks. A 503 or 429 returns `ErrRateLimited`, and the gate holds back later requests by the `Retry-After` delay (capped at 300 s, default 5 s). The client never retries on its own.
- **Bounds:** each request has a timeout (default 10 s, which includes waiting for a rate slot). Replies are limited to 1 MB and images to 10 MB; anything larger fails with `ErrResponseTooLarge` instead of being truncated.
- **Cancellation:** every call takes a `context.Context`. A cancelled context sends nothing.

## Local artwork

For a Local track, Track Info's artwork is, best first (Final Feathers, owner decision on #41): the picture embedded in the file; the folder's cover file (also when the embedded picture does not decode); with metadata enrichment on, the cover of a verified release; then the cover of the album confirmed for the recording (by the release group its tags name, the verified release's own album, or the one album the identified recording is on); else none. The track's own artwork always wins: nothing below it is fetched, or its album asked for, while an own image shows or is still loading.

- **Verified release.** The release `Resolve` verified by the file's album title, as above, or the release the file's own tags name, when the recording identified by artist and title lists it (`Resolution.ListedRelease`). The tag ID is a Vorbis comment `MUSICBRAINZ_ALBUMID` (FLAC, Ogg Vorbis, Ogg Opus), an ID3v2 `TXXX` frame `MusicBrainz Album Id` (MP3, AIFF, DSF), or an MP4 freeform atom `MusicBrainz Album Id` (M4A), as MusicBrainz Picard writes them. It is read with the embedded metadata the tag parser already reads when the track starts playing, kept on the playing track only (not in the catalog), and taken only as one well-formed ID; several joined in one value or a malformed value count as none, and so do two values that disagree where the parser keeps both: two ID3 frames, or two spellings of the name. The parser keeps a Vorbis comment or MP4 freeform name only once (Vorbis names regardless of case), with the last value it read, so a name repeated exactly gives that value, still trusted only if the recording lists it. A tagged release comes before one the album title picked, since it names the edition the file was tagged with. A tag ID the recording does not list is not trusted, and it is never sent: sending it to MusicBrainz would be a new transmission, which the current disclosure and the Settings question rule out. Recording IDs and ISRCs are not read: neither alone names an album.
- **Tagged album.** With no verified release, the release group the file's tags name (Vorbis comment `MUSICBRAINZ_RELEASEGROUPID`, ID3v2 `TXXX` or MP4 freeform atom `MusicBrainz Release Group Id`, read and taken as the release ID is) is the album when the recording identified by artist and title lists a release in it (`Resolution.ListedReleaseGroup`). The search reply already names each listed release's group, so this is matched on this machine: MusicBrainz is asked nothing more and the tag ID is never sent to it. Only that confirmed group goes to the Cover Art Archive, for its representative cover. It comes before the album cover below, so a tagged album is never replaced by an inferred studio album. A group the recording lists no release in is not trusted.
- **Verified release without a front.** When the Cover Art Archive has no front for the verified release (a 404), its own release group, as the same MusicBrainz reply named it (`VerifiedRelease.Group`), gives its representative cover instead: one release-group front, nothing more asked of MusicBrainz. That is the verified release's own album, never another album. A release front that is refused or is not an image does not give way, and neither does a failure, which is tried again at the next open.
- **Album cover.** With no verified release and no tagged album, the [station album cover](#station-album-cover)'s stage, Session, resolver gate, guarded image client, identity and key rules are reused, following the Local playback (its start) instead of a station's title. Its query is only the recording ID the text lookup identified, never searched by text: without an album title, the recording's representative album (`RepresentativeRecording`, then one release browse); with one, a recording lookup whose releases titled as the album are matched on this machine and must all be in one release group, asked only when the search reply listed several releases with that title (editions). An album title that none of the recording's releases carries, a release list that may be incomplete, or an ambiguous search asks nothing and shows nothing: the original studio album convention never overrides a different Local album. A failed load is logged as `local album artwork:` with a fixed category.
- **Never.** Spotify and other providers' tracks are not looked up, and keep their provider's artwork. Nothing is written to files or tags, and nothing scans the library.

## Data transmission

With metadata enrichment on, ddsonic sends the following. Off (the default), it sends nothing.

| To | What | When |
|---|---|---|
| MusicBrainz web service | the track's artist and title, as a search query (`/ws/2/recording?query=…`): a local file's artist and title tags, or a station's admitted "Artist - Title" | a track that has both starts playing and its answer is not already cached for the session |
| MusicBrainz web service | a station's admitted artist, title and album, as an album search (`/ws/2/release-group?query=…`) and, for the one album it names, a track search on it (`/ws/2/recording?query=…rgid:<group>`); a release or release-group ID the station named (`/ws/2/release/<id>`, `/ws/2/release-group/<id>`); or the recording ID the text lookup identified, as one release browse (`/ws/2/release?recording=<id>`) | [station album cover](#station-album-cover): Track Info is open on the station playing that song, artwork is on, nothing better is ahead (except for a station's IDs, which come first), no proxy applies to the Cover Art Archive, and the answer is not already cached for the session |
| MusicBrainz web service | the recording ID the Local text lookup identified (an ID MusicBrainz itself returned): one release browse (`/ws/2/release?recording=<id>`) when the file has no album title, or one recording lookup (`/ws/2/recording/<id>`) when its album title matched several releases of that recording; never the album title or any tag | [Local album cover](#local-artwork): Track Info is open on the Local track playing, artwork is on, the track has no valid embedded or folder artwork, no verified release and no listed tag release group, no proxy applies to the Cover Art Archive, and the answer is not already cached for the session |
| Cover Art Archive (and the Internet Archive host it redirects to) | only a verified release ID | Track Info shows artwork, and the local track playing has none of its own |
| Cover Art Archive (`coverartarchive.org`, and `archive.org` only) | only a confirmed release group ID | the station or Local album cover above, once its album is confirmed; for a Local track also the album a listed tag release group names, or a verified release's own album when the release has no front ([Local artwork](#local-artwork)); unless its image is already in memory or known missing for the session |
| both | ddsonic's name, version and project URL (User-Agent), and the user's IP address as with any request | every request |

Nothing else is sent: no local file's album title, MusicBrainz IDs from tags, file paths, account names, listening history or provider tokens. A local file's album title is used only on this machine, to choose a release (or, for several editions, an album) among the recording's releases MusicBrainz returned, and is not sent. A local file's own release and release-group IDs are used only on this machine too, to recognise one of those releases or the album one is in ([Local artwork](#local-artwork)). A station's album is sent only for its cover, as above; the station's text lookup stays its artist and title. No ID from a local file's tags is ever sent, so the app never makes the known-ID lookups for local tracks that the resolver supports (see [How a track resolves](#how-a-track-resolves)); only the [qualification probe](#qualification-probe) exercises them, with public documentation IDs. Only the track playing now is looked up, once per playback (a cached answer is reused for the session), and nothing is looked up in bulk: no scanning of the library, playlists or history.

## Spotify

Tracks whose `Source` is `spotify` are never resolved, which keeps Spotify metadata out of any request to another service. This stays the default until Spotify's developer terms have been reviewed for this use. Changing it means changing `DefaultDisabledSources` or passing `DisabledSources`, and should be a deliberate, recorded decision.

## Track Info wiring

`ui/model` wires the `Session` into Track Info, behind `metadata_enrichment` (off by default), for an injected `MetadataService` (any `Resolver`; `*Client` is one):

```go
m.SetMetadataLookup(client, func(msg tea.Msg) { go prog.Send(msg) }) // main_metadata_ddsonic.go, only when on
defer m.CloseMetadataLookup()                                       // after the program ends
```

- **What is looked up.** The track playing now, as an artist and title search: a local file with artist and title tags (`Source: "local"`, with its album, which the resolver uses locally and does not send), or a live station's stream title as `Artist - Title`, only when the UI admits it for the start it requested and saw succeed (`Source: "radio"`). No query carries a recording or release ID. Spotify and other providers' tracks are never looked up.
- **Playback, not text.** After every `Update` the model compares the playback now with the one it follows: the start's stream generation and, on a station, the admitted title's pipeline and title revision. A different playback is `Stop` then `Request`, even for the same `Query`, so a replay, a restart or A→B→A asks again, and every answer is `Admit`ted on the event loop. The title revision follows the song, not every report of it (#38): it moves with a new title, and with an album the station named that is replaced or withdrawn under the same title, so an answer kept for an old album never shows for a new one. Artwork the station names, and an album first named for a song already being looked up, neither ask again nor clear what Track Info shows. A station's query is still only its artist and title.
- **What shows.** Track Info, for the playing track only, adds `MusicBrainz recording: <title> · <credit>` and, only for a verified release, `MusicBrainz release: <title>`. Anything short of an identification (no match, ambiguous, failure) shows nothing; no candidates are offered. The source's own fields are unchanged.
- **Cover art.** With artwork display on and an injected service that fetches covers (`*Client`), a playing local track whose release was verified gets that release's front cover as a Track Info artwork candidate. It comes after the track's own artwork (embedded picture, folder cover or provider art) and before a station's permitted artwork. It is fetched only when Track Info opens on it, which means the track has no artwork of its own, through `FrontCover`. It is decoded in memory with `artwork.Decode` and kept only in Track Info's in-memory image cache, never on disk. Its key names the followed playback and the release, so an image that arrives after a replay, a track change or opt-out is refused and not kept. A missing cover (404) or a failure shows no image, as before. A station's title is never given a release's cover: it carries no edition to verify. A station's album can give it an album's cover instead ([below](#station-album-cover)), and so can a Local track's ([Local artwork](#local-artwork)).
- **Off.** Turning `metadata_enrichment` off stops the lookup in flight (the album's too), empties the cache, refuses queued answers and removes the lines.
- **Isolation.** Lookups run on the `Session`'s goroutines and reach the program through the non-blocking `send`; `Update` never waits on them, quitting only cancels, and nothing in the lookup touches playback.

## Station album cover

A live station's song can show its album's representative cover in Track Info (#38, Cover Duck). This is the one path, and it is limited on purpose:

- **Input, in two stages (Pretty Good Duck).** *Definitive:* the MusicBrainz release or release-group ID the same report named for the admitted title (a chained Ogg Vorbis stream's `MUSICBRAINZ_ALBUMID` or `MUSICBRAINZ_RELEASEGROUPID` comment, `StreamTitleEvidence.AlbumID`), sent as those IDs only. *Matched:* the admitted `Artist - Title` with the album the report named (a chained Ogg `ALBUM` comment), sent as those three fields only; or, with no album named, the recording the station's text lookup already identified, sent as its ID only. That recording is the one `Resolve`'s artist and title search names when its reply holds every match (`count` no larger than the recordings returned, at most 25) and exactly one recording matches title and credit exactly without a disambiguation naming a version the title does not (live, remix, demo, alternate take…); several such recordings, an incomplete reply, or only versions give none, so jazz standards, classical works credited to performers, and songs with more than 25 matching recordings fall back. An ICY title names no album or ID, so ICY stations use the matched stage through the text lookup.
- **When.** Only with `metadata_enrichment` on, artwork on, a terminal that draws images, and Track Info open on that station while it plays. The definitive stage is asked even while the broadcaster's artwork shows, since it comes first; the matched stage only with no better candidate ahead (the broadcaster's artwork for the recording, or the track's own). A definitive identity not confirmed, or confirmed with no front, gives way to the matched stage. Artwork on alone, a closed Track Info, Station Details, or another selected track sends nothing. There is no prefetch.
- **Resolution.** `ResolveAlbum` through a second `Session` (its own cache, keyed by the exact query, at most 256 answers). Its identity is the station's title identity (station, start, pipeline, title revision, title) plus the album: a new song, a new album, a reconnect or A→B→A is `Stop` then `Request`, so a late answer for an earlier one is refused, and a definitive answer (one album, or none: ambiguous, no match, not on the album) is remembered for the session, so the same song later sends nothing. A failure (network, 503) is not remembered: the logo shows, nothing is asked again while Track Info stays open, and the next open asks again through the gate, which a 503 or 429 holds back.
- **Order.** A definitive album's cover, then broadcaster artwork for the recording (unless it is exactly the station's favicon), then the track's own, then a matched album's cover, then the station's permitted artwork, which also shows while the album resolves, then nothing.
- **Image.** `ReleaseGroupFrontCover` on a second `Client` (`albumCoverService`) that shares the process's gates and User-Agent but whose transport is `artwork.Guard` (`coverArtGuard`). The guard approves any host (`artwork.AnyHost`): the [Cover Art Archive](https://musicbrainz.org/doc/Cover_Art_Archive/API) and whichever public host its redirects reach, an Internet Archive storage host included, with no list of hosts. It checks every request and redirect, dials only public addresses it resolved itself, and refuses when a proxy applies. The client refuses https→http and more than 5 redirects. The image is decoded in memory and kept in Track Info's image cache under a key naming the opt-in and the group, never on disk; the existing artwork disk cache is not used.
- **Proxy.** The guard refuses through any proxy, so with a proxy that applies to `https://coverartarchive.org` no album cover can load. Before resolving, the album resolver asks the guard (`Guard.Permits`, offline, reading the proxy environment afresh each time) whether it would send that request; if not, the station's album is not sent to MusicBrainz at all and the answer is "no album" (`cover-art-refused`), so the station's artwork shows. `NO_PROXY=coverartarchive.org,archive.org` lets the album be resolved and its image load: the image goes directly, through the guard, while the album goes to MusicBrainz as the text lookup does, through the proxy when one applies to `musicbrainz.org`. The text and Local lookups are not gated and use the proxy as [Production wiring](#production-wiring) says. Only the first hop is checked ahead: a proxy that applies only to `archive.org`, or a redirect the guard refuses (to http, beyond 5 hops, with credentials, or to a host that resolves to a non-public address), still refuses the image after the album was resolved.
- **Fail closed.** No confident album, a group without a front (404), a refused host, address, proxy or redirect: the station's artwork or none, and not asked for again for that album this session. A service failure is tried again at the next open.
- **Unqualified hosts.** The API documentation shows `http://` examples and a redirect to `archive.org/download/…`; MetaBrainz's artwork-redirect documentation and backup architecture describe the first hop over HTTPS. ddsonic asks `https://coverartarchive.org` and never follows a downgrade. Nothing beyond that first hop is inferred. Whether the live service redirects to `https://archive.org` and serves from there, or onward to an Internet Archive storage host (`*.us.archive.org`, say), has not been observed: no live request was made. Whatever host the chain reaches, the guard approves it by name (`artwork.AnyHost`, owner direction of 2026-12-10, as **Image** says) and still checks every hop and dials only public addresses; a refusal leaves the station's artwork. The live chain remains unqualified.

## Production wiring

`main_metadata_ddsonic.go` is the whole of it. `main.go` calls `wireMetadataLookup` after `SetMetadataEnrichment`:

- **Off by default.** `metadata_enrichment`, a root key of `config.toml`, is `false` unless `config.toml` says `true`; an invalid value keeps it off. Nothing ever turns it on but that line or a `y` to the Settings question (see [Turning it on and off](#turning-it-on-and-off)).
- **Built before opt-in, sending nothing.** `wireMetadataLookup` builds the `Client` and `Session` at start whatever the setting says, so Settings can turn it on while ddsonic runs. Building them sends nothing and starts no goroutine; while the setting is off, the `Session`'s `Enabled` is false, so `Request` sends nothing (`TestMetadataLookupWiredOffSendsNothing`, `TestMetadataSettingAsksBeforeTurningOn`).
- **Endpoints.** HTTPS only, the services' documented roots: `https://musicbrainz.org/ws/2` ([MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API)) and `https://coverartarchive.org` ([Cover Art Archive API](https://musicbrainz.org/doc/Cover_Art_Archive/API)). A cover is `GET https://coverartarchive.org/release/<id>/front-500`, which the archive answers with a redirect to the Internet Archive host serving the image (`archive.org` or an `*.archive.org` host). The client follows at most 5 redirects for one request and refuses https→http. That is the local cover's client, unchanged; the [station album cover](#station-album-cover)'s image client is guarded and approves any public host its redirects reach.
- **Identity.** Every request carries `User-Agent: ddsonic/<version> (https://github.com/DaphnisDuck/ddsonic)`, from `appmeta.UserAgent`: the project's name, version and contact URL, as MusicBrainz asks. No personal contact is sent.
- **Rate.** One `Gate` per service for the process (`musicBrainzGate`, `coverArtGate`), shared by every `Client` `main` builds. Requests to each service start at least one second apart, whatever asks. There is no automatic retry: the client never retries, a failed lookup is asked again only for a later playback, and a failed cover only when Track Info next opens on it, each through the same gate. A 503 or 429 holds the gate back by `Retry-After` (at most 300 s). A cover's redirect hops belong to its one logical request and are not gated separately. Two ddsonic processes have a gate each.
- **Proxy.** The lookup's client, which also fetches a local track's cover, has no injected transport in production, so it uses `metadataTransport`: net/http's standard settings, built afresh (`httpclient.NewEnvProxyTransport`), its proxy resolved for each request by `httpclient.ProxyFromEnvironment` as `httpclient.EnvProxy` resolves it. That is the scheme's `HTTPS_PROXY` or `HTTP_PROXY` (either case), else `ALL_PROXY`, with `NO_PROXY`'s bypass; an http(s) or socks5(h) proxy is used. A setting that applies but cannot be read, or a SOCKS5 proxy carrying credentials, fails the request: it is never sent directly instead. A transport a caller injects keeps its own handling, and the station album cover's image client is the guard's, which refuses through any proxy.
- **Bounds and cancellation.** Each request has a 10 s timeout, including its wait for a gate slot; replies are capped at 1 MB and images at 10 MB. A cover load also stops at Track Info's artwork timeout and when the library stops.
- **Teardown.** Answers reach the program through `go prog.Send`, which returns once the program has ended, so a lookup never blocks the event loop or teardown. When the program ends, `StopLibrary` cancels the lookup in flight and the deferred `CloseMetadataLookup` cancels it, delivers nothing more and waits for the lookup's goroutines; a request stalled on the network does not hold it up (`TestMetadataLookupTeardownIsBounded`).
- **What is never looked up.** Spotify tracks (`DefaultDisabledSources`, and Track Info sends only `local` and `radio` sources), other providers' tracks, and station titles the player has not admitted for the station playing. Nothing offers candidates or picks among them.

## Turning it on and off

**Library → Settings → Metadata & Lyrics → Metadata Enrichment** shows `On` or `Off`. Enter on it:

- **Off → On asks first.** A question over the list says what would be sent: the playing track's artist and title go to MusicBrainz, a local file's album stays on this machine, with artwork on a station's album goes too (for its cover), a verified release or album ID goes to the Cover Art Archive, and Spotify tracks are never sent. `y` turns it on; `n`, `Esc` or any other key keeps it off and sends nothing. On, it is saved as `metadata_enrichment = true` at the top of `config.toml` and takes effect at once: the track playing now is looked up. If the save fails, it stays off and the status line says why.
- **On → Off asks nothing** and takes effect before the save: the lookup in flight and any cover on its way are cancelled, an answer already on its way is refused, what Track Info showed from MusicBrainz is forgotten with the session's cache, and nothing more is sent. It is saved as `metadata_enrichment = false`. If that save fails, it stays off for this session and the status line says it was not saved; the next start reads `config.toml` again.

The save is the same section write as **Artwork in Track Info**: only that line changes, and comments and other settings are kept. The services' gates, the bounds above and `DefaultDisabledSources` apply whichever way it was turned on.

## Image rights and display

Cover Art Archive images belong to their rights holders, not to MusicBrainz, the archive or ddsonic. ddsonic only displays them, to the user who is playing the track, and bounds that display as follows:

- A cover is shown only in the user's own Track Info: for the local track playing, when that track has no artwork of its own and its release was verified or its album confirmed ([Local artwork](#local-artwork)), or for the station playing, as its song's confirmed album's representative cover (see [Station album cover](#station-album-cover)).
- It is fetched into memory, decoded and scaled for the terminal there, and kept only in Track Info's in-memory image cache for the session. It is never written to disk (not to `artwork/`'s disk cache, which covers do not use), never added to tags or files, never exported over IPC, and never sent anywhere else.
- Quitting, or `metadata_enrichment` being off, leaves no copy.

MusicBrainz's answers are shown the same way: as labelled lines in Track Info for the track playing, held in memory for the session.

## Qualification probe

`TestMetadataLiveProbe` (`main_metadata_probe_ddsonic_test.go`) checks the production wiring against the real services once. It is **skipped unless `DDSONIC_METADATA_LIVE_PROBE=1`**, so `go test ./...` never sends anything. It runs from the checkout, through Ducklab Build & Test:

```sh
DDSONIC_METADATA_LIVE_PROBE=1 go test -count=1 -timeout 3m -run '^TestMetadataLiveProbe$' -v .
```

It builds the service with `metadataService(true, …)`, the production endpoints, User-Agent and shared gates, and reads no config, library, history or other profile data. Its cases, in order:

| # | Case | Query | Requests | Expected |
|---|---|---|---|---|
| 1 | known release ID | release `76df3287-6cda-33eb-8e9a-044b5e15ffdd` (Cover Art Archive API documentation example) | 1 MusicBrainz | verified release, same ID |
| 2 | verified image | that release's front cover | 1 Cover Art Archive + redirect | an image that `artwork.Decode` decodes, in memory |
| 3 | source vs release | recording `b9ad642e-b012-41c7-b72a-42cf4911f9ff` (MusicBrainz API documentation example), no album | 1 MusicBrainz | recording identified, `release-unknown`, no release |
| 4 | source album | the same recording, album = its first release's title | 1 MusicBrainz | a verified release among the recording's releases with that title, `release-ambiguous`, or `release-incomplete` (the recording kept) when its release list reached MusicBrainz's 25-release cap |
| 5 | image or missing | case 4's verified release's front cover, if any | ≤ 1 Cover Art Archive + redirect | an image, or `ErrNoFrontCover` |
| 6 | ordinary text | case 3's title and credit, no IDs | 1 MusicBrainz | one recording and no release, or nothing |
| 7 | ambiguous | "Nirvana" – "Smells Like Teen Spirit", no album | 1 MusicBrainz | `ambiguous`, nothing identified |
| 8 | missing | release `00000000-0000-4000-8000-000000000000` (synthetic) | 1 MusicBrainz | `not-found` |
| 9 | no match | synthetic artist and title | 1 MusicBrainz | `no-match` |

That is 7 MusicBrainz requests and at most 2 logical Cover Art Archive requests. **Enforcement:** the probe's transport (`probeBudget`) admits at most 8 requests to `musicbrainz.org`, 2 to `coverartarchive.org` and 10 redirect hops (5 per cover), only over https, only with the project User-Agent, and a redirect only from the Cover Art Archive to `archive.org`/`*.archive.org`. Anything else is refused before it is sent. The budget is one per test process, so `-count=2` or a repeated run in the same process is refused rather than sent again; `-count=1` also keeps `go test` from replaying a cached result. Nothing retries: a failed case fails the probe and is not asked again. The probe logs each request's URL and status, each case's outcome, and the totals. `TestProbeBudgetRefusesBeyondItsCaps` checks the budget offline.

Behaviour that depends on timing or on catalogue data changing (a `stale-id` after a merge, the default sending nothing, the order of artwork candidates, refusing late answers) is checked by the offline tests with synthetic fixtures, not by repeated real requests.

## Follow-up boundaries

These are deliberately not in this slice.

- **Persistent cache.** The `Session` cache is in memory only. A cache that outlives the process would be a record of what was played: its keys are artist/title/album or source IDs, and a release ID identifies an album. Persisting it therefore waits for a permissions decision, covering whether to store results at all, under which opt-in, for how long, and how the user clears them. Until that decision, nothing is persisted. If it is approved:
  - store service results only (`Resolution` and `CoverImage` values, with `FetchedAt`), never play times, play counts or order;
  - expire definitive misses (`not-found`, `no-match`, `ambiguous`) sooner than resolved answers, and never persist a retryable failure;
  - clear the whole cache when the user opts out.

  `artwork/`'s disk cache is not appropriate as it stands. It names files by a SHA-256 of the image URL, and for Cover Art Archive art that URL contains the release ID, so the names can be recomputed from a list of releases. Other open questions: persist vs. cache vs. resolve dynamically (POST-1.0 catalog P-14), and whether a `stale-id` should be reported to the user.
- **Release.** The production wiring above is on a local branch. Publishing it, and whether a release turns it on for anyone (it stays off unless `config.toml` says otherwise), are the owner's decisions.
- **Cover art beyond the above.** A local track's own artwork always wins over the verified cover. Radio never gets a release cover. A failed cover fetch is not retried until Track Info opens again. The cover's bytes go nowhere but memory: persisting them waits on the Persistent cache decision.
- **Out of scope:** classical work/movement metadata, tag writing, and a general enrichment framework.
