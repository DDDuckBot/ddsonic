# MusicBrainz resolver and Cover Art Archive (isolated slice)

`internal/musicbrainz` resolves a track to MusicBrainz identifiers and fetches a release's front cover from the Cover Art Archive. **The app builds no `Client` yet:** Track Info's lookup (`ui/model/metadata_lookup_ddsonic.go`) takes one only when a caller injects it, and nothing does (see [Track Info wiring](#track-info-wiring)). The package has no default service hosts, so it reaches no service until a caller names one. Its tests use only local `httptest` servers and synthetic fixtures.

`plan.md` lists "No automatic metadata correction or MusicBrainz enrichment" as a non-goal "until explicitly scheduled". This slice was scheduled as a local code slice. It corrects nothing: source tags and provider metadata are never changed. Wiring it into the app remains a separate decision (see [Follow-up boundaries](#follow-up-boundaries)).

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
2. **Known IDs first.** A malformed ID is never sent (`invalid-id`). A 404 gives `not-found`. If the service answers with a different ID (a merged entity), the result is `stale-id`, because the source's ID no longer names what it named. A bad source ID ends resolution and does not fall back to a text search, so a wrong tag is reported instead of being papered over.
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

`FrontCover` asks for `<CoverArtBaseURL>/release/<verified release ID>/front-500`. It follows at most 5 redirects, the way the archive redirects to its image host, and refuses any redirect from https to http. It requires an `image/*` reply of at most 10 MB, the same bound `artwork/` uses. It returns the bytes and the content type. A 404 is `ErrNoFrontCover`. Release-group art, back covers and other images are out of scope.

## Bounds, identity, rate

- Every request carries `User-Agent: ddsonic/<version> (<project URL>)` (`appmeta.UserAgent`), which is the descriptive application identity MusicBrainz asks for. MusicBrainz requests also send `Accept: application/json`.
- **Rate:** a `Gate` spaces requests to one service at least `interval` apart, across every goroutine and `Client` sharing it. The default is one request per second, as MusicBrainz asks. A 503 or 429 returns `ErrRateLimited`, and the gate holds back later requests by the `Retry-After` delay (capped at 300 s, default 5 s). The client never retries on its own.
- **Bounds:** each request has a timeout (default 10 s, which includes waiting for a rate slot). Replies are limited to 1 MB and images to 10 MB; anything larger fails with `ErrResponseTooLarge` instead of being truncated.
- **Cancellation:** every call takes a `context.Context`. A cancelled context sends nothing.

## Proposed data transmission

Once the resolver is wired in, enabling it would send the following.

| To | What | When |
|---|---|---|
| MusicBrainz web service | a recording or release ID from the track's tags | the track has one |
| MusicBrainz web service | the track's artist and title, as a search query | the track has no IDs |
| Cover Art Archive (and the image host it redirects to) | a verified release ID | a front cover is wanted |
| both | ddsonic's name, version and project URL (User-Agent), and the user's IP address as with any request | every request |

Nothing else is sent: no file paths, account names, listening history or provider tokens. The album title is used locally to choose a release and is not sent. Wiring the resolver in should make it opt-in and say plainly in the settings documentation what is sent.

## Spotify

Tracks whose `Source` is `spotify` are never resolved, which keeps Spotify metadata out of any request to another service. This stays the default until Spotify's developer terms have been reviewed for this use. Changing it means changing `DefaultDisabledSources` or passing `DisabledSources`, and should be a deliberate, recorded decision.

## Track Info wiring

`ui/model` wires the `Session` into Track Info, behind `metadata_enrichment` (off by default), for an injected `MetadataService` (any `Resolver`; `*Client` is one):

```go
m.SetMetadataLookup(client, func(msg tea.Msg) { go prog.Send(msg) }) // nothing calls this yet
defer m.CloseMetadataLookup()                                       // after the program ends
```

- **What is looked up.** The track playing now: a local file with artist and title tags (`Source: "local"`, with its album), or a live station's stream title as `Artist - Title`, only when the UI admits it for the start it requested and saw succeed (`Source: "radio"`). Spotify and other providers' tracks are never looked up.
- **Playback, not text.** After every `Update` the model compares the playback now with the one it follows: the start's stream generation and, on a station, the admitted title's pipeline and revision. A different playback is `Stop` then `Request`, even for the same `Query`, so a replay, a restart or A→B→A asks again, and every answer is `Admit`ted on the event loop.
- **What shows.** Track Info, for the playing track only, adds `MusicBrainz recording: <title> · <credit>` and, only for a verified release, `MusicBrainz release: <title>`. Anything short of an identification (no match, ambiguous, failure) shows nothing; no candidates are offered. The source's own fields are unchanged.
- **Cover art.** With artwork display on and an injected service that fetches covers (`*Client`), a playing local track whose release was verified gets that release's front cover as a Track Info artwork candidate. It comes after the track's own artwork (embedded picture, folder cover or provider art) and before a station's permitted artwork. It is fetched only when Track Info opens on it, which means the track has no artwork of its own, through `FrontCover`. It is decoded in memory with `artwork.Decode` and kept only in Track Info's in-memory image cache, never on disk. Its key names the followed playback and the release, so an image that arrives after a replay, a track change or opt-out is refused and not kept. A missing cover (404) or a failure shows no image, as before. A station's title is never given a cover: it carries no edition to verify, so the station's permitted artwork stays its fallback.
- **Off.** Turning `metadata_enrichment` off stops the lookup in flight, empties the cache, refuses queued answers and removes the lines.
- **Isolation.** Lookups run on the `Session`'s goroutines and reach the program through the non-blocking `send`; `Update` never waits on them, quitting only cancels, and nothing in the lookup touches playback.

## Follow-up boundaries

These are deliberately not in this slice.

- **Persistent cache.** The `Session` cache is in memory only. A cache that outlives the process would be a record of what was played: its keys are artist/title/album or source IDs, and a release ID identifies an album. Persisting it therefore waits for a permissions decision, covering whether to store results at all, under which opt-in, for how long, and how the user clears them. Until that decision, nothing is persisted. If it is approved:
  - store service results only (`Resolution` and `CoverImage` values, with `FetchedAt`), never play times, play counts or order;
  - expire definitive misses (`not-found`, `no-match`, `ambiguous`) sooner than resolved answers, and never persist a retryable failure;
  - clear the whole cache when the user opts out.

  `artwork/`'s disk cache is not appropriate as it stands. It names files by a SHA-256 of the image URL, and for Cover Art Archive art that URL contains the release ID, so the names can be recomputed from a list of releases. Other open questions: persist vs. cache vs. resolve dynamically (POST-1.0 catalog P-14), and whether a `stale-id` should be reported to the user.
- **Production wiring.** `main` builds no `Config`, `Client` or `Gate` and calls no `SetMetadataLookup`. Production hosts, one shared `Gate` per service, which sources are enabled, and the settings documentation of what is sent remain decisions for that step.
- **Cover art beyond the above.** A local track's own artwork always wins over the verified cover. Radio never gets a release cover. A failed cover fetch is not retried until Track Info opens again. The cover's bytes go nowhere but memory: persisting them waits on the Persistent cache decision.
- **Out of scope:** release-group art, classical work/movement metadata, tag writing, and a general enrichment framework.
