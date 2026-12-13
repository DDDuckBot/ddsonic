# Retired provider code

ddsonic 1.0 shipped four sources: cliamp radio, Radio, Local and Spotify. The other providers it inherited from cliamp were unsupported. None was offered in setup or reachable from the CLI, the library or IPC ([cli-audit.md](cli-audit.md)), and the executable still linked their code.

The account providers were never built, because `hideProviders` blanked their configuration first. The podcast directory was the exception:
- `main.go` built it on every start and deferred its `Close`, and `supportedOnly` dropped it only afterwards.
- Building it read `podcast_subscriptions.json` and `podcast_progress.json` if they were there.

#302 first stopped that construction (`podcast_startup_ddsonic_test.go`). The owner then retired the code of seven of the providers. Nothing a ddsonic user can reach changes.

## Retired

| Package | Recovery reference |
| --- | --- |
| Audiobookshelf | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/audiobookshelf` |
| Emby | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/emby` |
| Lyrion | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/lyrion` |
| Podcasts | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/podcast` |
| Qobuz | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/qobuz` |
| Tidal | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/tidal` |
| Yandex Music | `af9695a6052cfb0d11af1b094ff679448f16fb13:external/yandex` |

Their wiring went with them. At the same commit it is in these places:

- `main.go` (construction, source resolvers and sign-in observers)
- `commands.go` (the `qobuz` and `tidal` commands, which ddsonic already removed from its CLI)
- `cmd/setup.go` (their setup entries, which ddsonic never offered)
- `config/config.go` (their configuration types)

Their tests are in the same packages and files at that commit.

`git show af9695a6052cfb0d11af1b094ff679448f16fb13:external/qobuz/doc.go` reads a file, and `git archive af9695a6052cfb0d11af1b094ff679448f16fb13 external/qobuz | tar -x` restores a package. A provider brought back is a new admission. It needs its own decision on configuration, sign-in, dependencies, ownership and tests.

## Kept

- **Navidrome, Plex and Jellyfin** stay in `external/`, with `internal/embyapi` (the Emby API client Jellyfin uses) and `internal/netdiag`, for a future admission. ddsonic builds none of them, and since #302 the executable does not link them (`inactive_providers_ddsonic_test.go`). Their unused wiring left ddsonic's own code. At `af9695a6052cfb0d11af1b094ff679448f16fb13` it is in these places:
  - `main.go`: construction, the Jellyfin source resolver, and its restored-context resume (`restoreJellyfinContext`, tested in `jellyfin_restore_test.go`)
  - `cmd/setup.go`: their setup entries, and the `saveSection` writer only they used
  - `config/config.go`: the `Config` fields

  Their configuration types (`config.NavidromeConfig`, `PlexConfig`, `JellyfinConfig`) and `config.SaveNavidromeSort` stay, because the kept packages use them.
- **Direct-stream classification.** The player still treats the stream addresses these servers used as finite files, with seeking and gapless playback ([playback.md](playback.md)). That includes the addresses of the retired ones. `player/direct_stream_ddsonic.go` holds the classification, and `directstream_parity_ddsonic_test.go` pins it to the original.
- **Your files.** `config.toml` sections for these providers (`[lyrion]`, `[emby]`, `[audiobookshelf]`, `[qobuz]`, `[tidal]`, `[yandex]`, `[podcast]` and the others) are read past and never rewritten. `podcast_subscriptions.json`, `podcast_progress.json` and the providers' credential files are neither read nor deleted.

## Licenses and attribution

The retired code is cliamp's, under its MIT license ([LICENSE](../../LICENSE)): copyright Bjarne Øverli, with ddsonic's changes copyright DaphnisDuck. The license and notices are unchanged. The retired code's own notes credit the public material it drew on, and these credits stay in history with it:

- **Qobuz.** Request signing, bundle scraping and OAuth follow the Go client Aeneaj/qobuz-dl-go. The `bundle.js` secret and seed extraction is adapted from DashLt/spoofbuz. It was cross-checked against the reverse-engineered API notes in SofusA/qobine (`qobuz-api.md`).
- **Tidal.** It used the private client API that the python-tidal ecosystem uses, and followed python-tidal's client-credential and user-agent conventions.

Linking no longer depends on any of this code, so the executable's `THIRD_PARTY_NOTICES` needs no change for it.
