# MusicBrainz resolver and Cover Art Archive (isolated slice)

`internal/musicbrainz` resolves a track to MusicBrainz identifiers and fetches a release's front cover from the Cover Art Archive. **Nothing in ddsonic calls it yet.** It has no default service hosts, so it reaches no service until a caller names one. Its tests use only local `httptest` servers and synthetic fixtures.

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

## Follow-up boundaries

These are deliberately not in this slice.

- **Cache.** `Resolution` and `CoverImage` are plain values with `FetchedAt` and the release ID, which is enough for a later cache to key and expire them. Open questions:
  - persist vs. cache vs. resolve dynamically (POST-1.0 catalog P-14);
  - how long a `not-found` or `ambiguous` answer stays cached;
  - whether a `stale-id` should be reported to the user.
  
  Downloaded art would fit `artwork/`'s existing disk cache.
- **Presentation.** No UI shows anything yet. A presenter should label enriched values as MusicBrainz's, keep them separate from the source's own tags, and show nothing when `Match` is `none`.
- **Wiring.** No `Config` is built anywhere in the app. Production hosts, the opt-in setting, one shared `Gate` per service, and which sources are enabled are all decisions for the wiring step.
- **Out of scope:** release-group art, classical work/movement metadata, tag writing, and a general enrichment framework.
