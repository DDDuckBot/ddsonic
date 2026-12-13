# Porting from upstream cliamp

ddsonic takes improvements from [bjarneo/cliamp](https://github.com/bjarneo/cliamp) by **selective port**: each upstream release is reviewed, and only the changes that matter to ddsonic are ported, one at a time, through [#107](https://github.com/DaphnisDuck/ddsonic/issues/107). Selective porting is the default the owner adopted on [#74](https://github.com/DaphnisDuck/ddsonic/issues/74), superseding the full merge planned in [#31](https://github.com/DaphnisDuck/ddsonic/issues/31); whole upstream releases are not merged unless the owner decides otherwise. Suitable ddsonic improvements can still be contributed upstream.

## Remotes

```sh
git remote -v
# origin    git@github.com:DaphnisDuck/ddsonic.git
# upstream  https://github.com/bjarneo/cliamp.git
```

If `upstream` is missing, add it, and keep cliamp's tags out of your tag list:

```sh
git remote add upstream https://github.com/bjarneo/cliamp.git
git config remote.upstream.tagOpt --no-tags
git config --add remote.upstream.fetch '+refs/tags/*:refs/upstream-tags/*'
```

cliamp's release tags (`v1.0.0` to `v2.3.0` and later) share names with ddsonic's own, and their release workflow has no repository check: pushed to ddsonic's GitHub, each would publish a cliamp release there. With the two settings above, a fetch files them under `refs/upstream-tags/` (`git log refs/upstream-tags/v2.3.0`), where `git tag` doesn't list them and `git push --tags` doesn't send them. A clone that already has them as tags can drop them with `git tag -d` after the next fetch. GitHub also refuses new tags unless the tag ruleset is switched off for a release; see [releasing.md](releasing.md).

## Selective ports

The input is upstream's latest release tag. `upstream/main` is never merged; it may be inspected for a named fix that has not reached a release yet, and that fix is ported on its own after review (owner's standing policy, restated 2026-11-09).

```sh
git fetch upstream   # files upstream's tags under refs/upstream-tags/
git log --oneline refs/upstream-tags/<last-reviewed>..refs/upstream-tags/<tag>
```

`<last-reviewed>` is the last upstream tag reviewed, as recorded on #107. When a review is finished, record the new tag there.

The [pre-1.0 triage](upstream-triage.md) is a historical record; the leads it deferred are carried on #107, apart from its YouTube Music ones, which ended with YouTube's retirement ([youtube.md](youtube.md)). For each candidate worth taking:

1. Check that the defect or improvement exists in ddsonic's current code.
2. Record a disposition on #107 with the upstream commit and that finding: port, rewrite, defer, or no action (for example, code ddsonic does not reach). When a port or rewrite fixes behavior, write a test that fails on ddsonic first.
3. Port the smallest change that keeps ddsonic's behavior, on an ordinary branch from `main`, and merge it by PR; `main` is public and is never rebased.
   - When the upstream code still matches, use `git cherry-pick -x <commit>`. It keeps the upstream author and records the source commit.
   - Otherwise port by hand. The commit message names the source commit (`bjarneo/cliamp@<commit>`) and credits the upstream author, for example with a `Co-authored-by:` trailer.
4. Run `make check`. A port that needs a dependency change is split from it and goes through #107's dependency review.

Keep both histories: the fork's ancestry from upstream stays, and the [source provenance](../../SOURCE-PROVENANCE.md), `LICENSE` notices, README credits and `third_party` provenance are unchanged by a port.

## Ownership and conventions

Decide by the behavior a change touches, not by where its file came from:

| Where | Convention |
| --- | --- |
| **ddsonic-owned behavior:** the library, catalog and catalog sync, saved-library semantics, provider orchestration, the Spotify token, session and recovery layer, release packaging, acceptance coverage | Ordinary Go package, file and test conventions. Edit an inherited file directly where it holds that behavior. New code needs no `// ddsonic:` marker and no `*_ddsonic.go` split for merge compatibility. |
| **Shared foundations** still worth comparing with upstream or porting from it, such as recognizable local playlist, audio, visualizer and terminal helpers | Keep diffs small. Add a `// ddsonic:` marker (`# ddsonic:` in Makefiles and TOML) or a separate file when it makes the next comparison or upstream contribution materially easier: a split for cohesion, a marker for a concrete maintenance need. Leave upstream code unreformatted. |
| **Mixed areas:** Spotify playback wiring, the root command, configuration, the UI | Decide per behavior. The saved-library workflow in an inherited UI file is ddsonic's; a generic terminal fix there may follow upstream's structure. A PR that changes which project owns a behavior says so and why. |
| **Vendored SDK, patch set, contract tests, release provenance** | Unchanged: [Bumping go-librespot](#bumping-go-librespot) and [the local replacement](#the-local-go-librespot-replacement) below, and [releasing.md](releasing.md). |

Existing file names and markers stay where they are; they are revisited only when a change already touches that code for its own reasons. Not every ddsonic edit to an upstream file carries a marker, so a missing marker is no evidence that a line is upstream's.

ddsonic's docs go in `docs/ddsonic/`. Upstream's `docs/` describes cliamp and is not edited for ddsonic-only changes.

## Module path

The Go module path stays `github.com/bjarneo/cliamp`. ddsonic keeps its own files; see [files.md](files.md).

- Go names an executable after the last element of that path, so a plain `go build` or `go install .` writes `cliamp`, and `go install github.com/DaphnisDuck/ddsonic@<version>` is refused. The Makefile and `packaging/release.sh` name the binary themselves (`-o ddsonic`); `TestMakeNamesTheBinary` holds the Makefile to that, and the release build runs the `ddsonic` it made.
- A module rename, a `cmd/ddsonic` entry point, and versioned `go install` are three separate decisions, none made. Versioned `go install` would also need a `go.mod` without `replace`, so the local go-librespot and dhowden/tag replacements would have to go, and a native toolchain for the cgo audio dependencies.

## Upstream files ddsonic removed

These build, install or present cliamp, so ddsonic deleted them rather than carry them (2026-10-04):

- `site/`: cliamp's website and its `install.sh`, which downloads cliamp.
- `flake.nix`, `flake.lock`, `nix/`: the Nix package, which builds this checkout as `cliamp`. ddsonic has no Nix package.
- `cliamp.desktop`, `Cliamp.png`, `Cliamp.svg`, `Cliamp.ico`, `cliamp_windows.rc`, `logo.txt`: cliamp's launcher, logo and Windows icon resource.
- `CNAME`.

A port never brings one of them back, and a file upstream adds under these paths is not ported. ddsonic's own icon and launcher are new files under ddsonic's names: the artwork in `assets/branding`, the entry in `packaging/linux/ddsonic.desktop`, installed by `packaging/desktop.sh`. A website, when it exists, is added the same way. ddsonic has no Nix package.

The code behind the `open`, `protocol`, `radio` and `mono` commands was removed too (2026-12): `open.go`, `internal/deeplink`, `cmd/protocol*.go` (with its `cliamp-url-handler.desktop` template), `cmd/radio*.go`, `internal/globe`, `internal/worldmap`, `external/radio/stats.go`, the `--mono` flag and the TUI's mono socket handling. Their refusal stubs went too (#274): `buildApp` no longer lists them, so each word is a FILE argument like any other. An upstream change to these paths is not ported. The player's mono and the `mono` config key stay.

The `visstream` command and its only client, `ipc/stream.go` (`StreamBands`), were removed too (#302), with `eq --band`: `eqCommand` in `commands.go` sets presets only. An upstream change to `visstream`, `StreamBands` or the band flag is not ported. The IPC `spectrum.get` method and the `eq` operation's band parameters stay.

The headless daemon was retired to Git history (#56, owner, 2026-12). ddsonic had refused `--daemon` and `-d` since 1.0, and it still does: exit 1, "flag provided but not defined", before any config, socket or log is made. Its dormant code and startup entry went: `daemon.go` (`runDaemon` and its v1 dispatch), `daemon_v2.go` (its v2 dispatch, runtime snapshots and job events), `daemon_directory_ddsonic.go` (its off-loop Radio directory lookups) and their tests (`daemon_action_ddsonic_test.go`, `daemon_device_ddsonic_test.go`, `daemon_directory_ddsonic_test.go`, `daemon_ipc_test.go`, `daemon_mute_ddsonic_test.go`, `daemon_playback_test.go`, `daemon_stream_title_test.go`, `daemon_v2_test.go`), the `--daemon` flag in `buildApp` and the daemon branches of `run` in `main.go`. To recover any of it, read it at `af9695a6052cfb0d11af1b094ff679448f16fb13`, the protected `main` it was retired from: `git show af9695a6052cfb0d11af1b094ff679448f16fb13:daemon.go`. An upstream change to these paths is not ported. The TUI's IPC (the socket, the v1 and v2 protocol, request lifecycle, jobs and events), the command-line clients and controls, MPRIS and Now Playing, playback, the queue and the stores stay, as do the `ipc` package's message types. The command-line tests that used the daemon as their running player now use the TUI's model (`tui_ipc_player_ddsonic_test.go`). The upstream pages that describe headless mode ([headless.md](../headless.md) and its mentions elsewhere) describe cliamp, not ddsonic.

## Upstream Spotify code ddsonic replaced

In `external/spotify`, ddsonic's token coordinator, playback bundle and build phases (the `*_ddsonic.go` files; design in [design/spotify-token-coordinator.md](design/spotify-token-coordinator.md)) replace parts of upstream's `session.go` and `provider.go`. An upstream change to these is ported by hand into ddsonic's side:

- Removed from `session.go`: `persistingTokenSource`, `webAPITokenSource`, `Session.webApiWithBody`, `awaitSpotifyStream`, the bodies of `NewStream`, `Close`, `Reconnect`, `ReconnectInteractive` and `reconnect` (now in `playback_ddsonic.go` and `session_auth_ddsonic.go`), and the `sess`, `player`, `devID` and `tokenSource` fields of `Session`. `Session.mu` is a plain mutex.
- Removed from `provider.go`: the body of `ensureSession` (now `build_ddsonic.go`), and the retry loop of `webAPIWithBody` (now `request_ddsonic.go`).
- Removed upstream tests, each re-expressed against ddsonic's code: `TestAwaitSpotifyStreamTimeoutCancelsTransportAndReleasesReadLock`, `TestAwaitSpotifyStreamRecoversSetupPanic`, `TestPersistingTokenSourcePersistsRotationOnce`, `TestPersistingTokenSourceDoesNotBlockOnSaveFailure`, `TestWebAPITokenSourcePersistsRotatedRefreshToken` (`session_test.go`) and `TestWebAPITokenRefreshIsBounded` (`token_timeout_test.go`).
- `testmain_test.go` in `external/spotify` sets `HOME` to a temporary directory; upstream's leaves it alone. Keep ddsonic's: with upstream's, a test that sets no config directory reads and writes the user's own stored sign-in.

## Bumping go-librespot

The contract gate (`make sdk-contract`, [acceptance.md](acceptance.md#the-go-librespot-contract-gate)) is written against one version. A bump of `github.com/devgianlu/go-librespot` in `go.mod`:

1. changes `sdkPin` in `external/spotify/sdkcontract/runner_test.go` in the same change;
2. runs the gate. If the helper or a test in `testdata` no longer compiles against the SDK's internals, port it;
3. reads each failure by what its test says of itself. A test marked **STOP** is an assumption the design depends on: the bump waits until section 4.3 of the design has been re-examined. A test marked as a **reviewed expectation** pins a limitation ddsonic works around; if the SDK has lifted it the test fails with "EXPECTATION CHANGED", ddsonic stays correct, and the expectation is updated in a change the reviewer sees, never silently.

Known behaviour of v0.9.1's access point to look at on every bump (2026-10-13, revised 2026-10-14 with patch `0002`; `external/spotify/playback_ddsonic.go`, `external/spotify/recovery_ddsonic.go`, and the contract tests named `...PeerClose...`, `...InFlightKeyAcrossReconnect`, `...FailedReconnectClosesAccessPoint` and `...CloseEndsTheKeyServiceAndLateAnswers`). Nothing reads the access point's connection until something calls `Accesspoint.Receive`, and the SDK's first caller is the first audio key request: until then pings go unanswered and a close by the peer goes unnoticed. ddsonic therefore calls `Receive` (with no packet types) when it makes a playback bundle. In v0.9.1 a key request that was sent before a reconnect was not sent again, waited out its 15-second deadline and stayed in the key provider until its access point closed; patch `0002` (below) ends it at once with `ConnectionReplacedError` instead, from the completed reconnect, and never sends it again. An access point whose reconnect fails for good closes itself. ddsonic's one recovery per play acts only on those typed outcomes, about the bundle and session build the failed open ran on (`originError`): a replaced connection opens the track once more on the same, healthy session; a closed access point rebuilds that build's playback and opens it once more; a failed write waits for positive evidence on its access point (a newer connection, its close, or the session's owner changing) before it does either; a key refusal keeps the existing silent rebuild, which asks for sign-in only when the stored credential can no longer make a session; a key refused again after that is a temporary failure, not a sign-in (#167: the SDK gives only Spotify's numeric code, and code 2 is not documented as throttling). None of it is a drop of a healthy bundle, and nothing is retried twice. If a later go-librespot starts its receive loop on connect, or changes what patch `0002` does, the matching contract tests fail and this is reconsidered in a reviewed change. None of this is reported upstream yet; whether to report it is the owner's decision.

A known defect of v0.9.1 to look at on every bump: `vorbis.Decoder.Close` freed the decoder's info before the dsp state that reads it, and could abort the process. Until #168, ddsonic therefore closed no Vorbis decoder, accepted or not, and every opened Vorbis decoder's native memory stayed retained until the program exited; about 141 KiB per open was observed with a test fixture and the host's libvorbis, not an established cost for every platform and not a measurement of a release binary ([acceptance.md](acceptance.md#decoder-items-corrections-2026-11-10)). The owner had accepted that on 2026-10-13 as a documented 1.0 limitation (`plan.md`, R9-4 and the Decisions log; [acceptance.md](acceptance.md)). Upstream go-librespot fixed the order in 522adcae8d65974352ed8c3f9c8676c33642e6aa; the local replacement (below) backports that hunk as patch `0004`, and ddsonic now closes a Vorbis decoder like MP3 and FLAC: once, by `releaseDecoder` (`external/spotify/playback_ddsonic.go`) when its stream is never accepted, and by `spotifyStreamer.Close` (`external/spotify/streamer.go`) after its I/O is cancelled when it was. The close is safe only with that patch: a bump must keep the fixed order. ddsonic does not reach into the decoder's unexported fields.

## The local go-librespot replacement

Since 2026-10-14 (owner decision: a tracked local downstream replacement for 1.0, no fork, nothing published, no upstream contact) `go.mod` replaces `github.com/devgianlu/go-librespot v0.9.1` with `./third_party/go-librespot`, the SDK's own tree checked into this repository, with its own `go.mod` and `go.sum` unchanged, so the build list is the one v0.9.1 selects. What binds it:

- `third_party/go-librespot.provenance`: the upstream module and version, its go.sum hashes (`base-h1`, `base-gomod-h1`; Go authenticates these when the gate downloads the base), each patch in the order it applies with its SHA-256, and `active-h1`, the dirhash of the tracked tree computed locally (it is not an upstream hash).
- `patches/go-librespot/`: the changes, one unified diff each against the base, applied in order. The changed and added files carry a dated modification notice (GPL-3 section 5(a)).
  - `0001-player-guard-cdn-quarantine-map.patch` guards `Player.cdnQuarantine` with a mutex held for each map access alone and never across network work (the CDN-map race, `plan.md`).
  - `0002-audio-key-requests-across-connection-changes.patch` (the owner-authorized SDK change, design revision 10, S-A) changes `ap` and `audio` and adds `internal/keylink`:
    - the access point numbers its connections (`Accesspoint.Generation`: 0 before the first connect, one more for each successful authenticated connect or reconnect, with a channel closed when it moves on);
    - before it publishes a new generation, under its connection lock, it tells the one key provider attached to it (`internal/keylink`, installed by `ap`'s `init`; the first `NewAudioKeyProvider` on an access point owns it, a second one refuses every request with `ErrKeyProviderNotOwner`);
    - `Accesspoint.SendStamped` reports the generation of the connection it selects for a write, before the write is attempted (a stamp, not proof that the packet reached that connection), and a delivery to a subscriber gives up once the access point is done;
    - the key provider is a writer and a receiver over a table of fenced requests: a request is ended once, logically, by its answer, its caller's context (also before it is committed), the access point's `Done`, a write that failed while the access point was open (`KeySendError`, or `ErrAccesspointClosed` if the access point is done by the time that result is decided), the replacement of the connection selected for its write (`ConnectionReplacedError{Sent, Now}`, decided from a completed publication, whether or not the write had completed) or its 15-second window (`DeadlineExceeded`, deferred while a newer connection is announced). Nothing is sent again by the SDK; sequence numbers are not reused (`ErrKeySequenceExhausted`); an answer that still arrives for an ended request is counted and dropped, no longer logged.
    `Send` and `Request` keep their signatures; T-S2 (below) holds the public API to exactly these additions.
  - `0003-audio-prefetch-single-flight.patch` (2026-10-15, design `reader-correction-design-proposal-rev5`, review 41) changes `audio/chunked-reader.go` only.
    - Before, every `ReadAt` started a worker for each of the next three chunks with no check. A worker for a chunk already being fetched waited on that chunk's condition. After a skip, those waiters stayed and drained about one per three seconds per stuck chunk.
    - Now `startPrefetch` reserves the chunk (its `fetching` flag, test-and-set under the chunk's lock) before it starts a worker. A chunk with data or an owner gets none. The worker, `prefetchWorker`, never waits on the condition.
    - On failure the worker releases the reservation and ends its WaitGroup accounting in one critical section, so a later admission of the chunk follows it. On success the cached data forbids another admission.
    - `fetchChunk`, `ReadAt`, `Close` and the retry schedule are unchanged, and no exported symbol changes.
  - `0004-vorbis-teardown-order.patch` (2026-12-01, #168) changes `vorbis/decoder.go` only: a backport of upstream go-librespot 522adcae8d65974352ed8c3f9c8676c33642e6aa's `decoderStateCleanup` hunk, which clears and frees the block, then the dsp state, then the comment and the info, so nothing is freed before what still refers to it. Upstream's accompanying test is not carried; ddsonic's own real-decoder tests (`external/spotify/vorbis_close_ddsonic_test.go`) cover the close. No exported symbol changes.
  - `0005-vorbis-short-final-chunk.patch` (2026-12-02, #107) changes `vorbis/decoder.go` only: a backport of upstream go-librespot d96f5601708a7b3e25abe7ae378e912cc325ec47's `vorbis/decoder.go` hunks, its code lines unchanged. The decoder reads its input in 4096-byte chunks; v0.9.1 turned the last, short one into `io.EOF` before decoding the pages in it, so up to 4096 bytes at the end of every Spotify Vorbis track (about 200 ms at 160 kbps) never played. The decoder now records that its input ended (an unexported `inputEnded` field), decodes the pages it already holds, and reports `io.EOF` once they are out; a seek clears the record, and a seek that reads to the end of the input sets it. Any other read error is returned as before. Upstream's accompanying test and fixture are not carried in the tree; ddsonic's tests (`external/spotify/vorbis_tail_ddsonic_test.go`) count the frames the fixtures' last pages declare, read, seek, cancel and dispose of the decoder through its public API, and use the same fixture (`external/spotify/testdata/sine_stereo.ogg.bin`). No exported symbol changes.
  - `0006-player-cancelled-cdn-setup-not-quarantined.patch` (2026-12-01, [#81](https://github.com/DaphnisDuck/ddsonic/issues/81)) changes `player/player.go` only.
    - Before, a stream setup abandoned while its first chunk was in flight quarantined every CDN host it was resolved to. The first host failed with the caller's cancellation, and each later host failed at once for the same reason. The next setup within the quarantine window skipped healthy hosts.
    - Now a first-chunk failure that wraps `context.Canceled` ends the setup at once. It quarantines no host and asks no further host. ddsonic's stream client produces that error in each window: before the request, while the headers are awaited, and while the first chunk's body is read.
    - Every other failure is quarantined as before, including a `context.DeadlineExceeded`. A host that failed earlier in the same setup stays quarantined. Patch 0001's locking, the retry schedule and the exported API are unchanged.
    - ddsonic ends an open's stream context with `context.DeadlineExceeded` as its cause when the caller's setup deadline passes first (`external/spotify/playback_ddsonic.go`, `openHandle`); every other ending (a skip, a retired bundle, a failed or discarded setup, an accepted stream's close) stays `context.Canceled`. Go's HTTP/1.1 transport fails an in-flight request with that cause; its HTTP/2 transport reports `context.Canceled`, which the stream client replaces with the stream's cause when that cause is not itself `context.Canceled` (`external/spotify/stream_cause_ddsonic.go`). So a host that stalls a setup into its deadline is still quarantined, and the next host fails at the stream client's own check with `context.Canceled` and is neither asked nor quarantined (`TestOpenDeadlineIsNotAnAbandonmentAtTheCDN`).
  - `0007-player-stream-owns-raw-input.patch` (2026-12-02, [#71](https://github.com/DaphnisDuck/ddsonic/issues/71)) changes `player/player.go` and `player/stream.go`.
    - Before, `NewStream` closed the raw input (the chunked HTTP reader, or the cached file) only when a setup failed. A stream that was set up kept a reader nobody could close: its downloads were never cancelled by their reader and its prefetch workers were never joined.
    - Now a successful `NewStream` hands the input to its caller as `Stream.Input` (an `io.Closer`, nil when there is nothing to close), and no longer closes it. A failed setup still closes it itself, as before.
    - ddsonic closes it once, after the decoder: `disposeStream` for a stream that is never accepted (by the caller before the open returns, or by the worker after the caller gave up, which the bundle's teardown waits for), and `spotifyStreamer.Close` for an accepted one (`external/spotify/playback_ddsonic.go`, `releaseInput`). Each first ends the stream's HTTP lifetime, which releases the reader's requests with the cause they had before, then waits for the workers in the reader's `Close`.
    - The exported API of `ap` and `audio` is unchanged. The upstream daemon in the same module still drops the input, as before.
  - `0008-player-close-rejected-decoder.patch` (2026-12-02, [#71](https://github.com/DaphnisDuck/ddsonic/issues/71)) changes `player/player.go` only, and applies after `0007`.
    - Before, a Vorbis, FLAC or MP3 decoder that `NewStream` had constructed and then rejected was dropped without being closed. That happened when its sample rate or channels were not the player's, or when the seek to the stream's position failed. Its native state stayed allocated.
    - Now the check and the seek are made by `settleDecoder`, with the same errors as before. A decoder it rejects is closed once with its own `Close` (Vorbis's returns nothing; FLAC's and MP3's error is dropped), before the rejection is returned and before the raw input is closed as before. An accepted decoder is not closed.
    - A decoder whose constructor fails is not touched: what a constructor frees of its own partial state is unchanged. Patch `0004`'s Vorbis teardown order is what makes the Vorbis close safe.
    - Two contract tests pin it (`testdata/player_decoder_dispose_test.go.txt`, active tree only).
- The gate (`make sdk-contract`) rebuilds the tracked tree from the authenticated base and the patches and requires the two to be identical, both to hash to `active-h1`, and the tracked tree with its patches reversed to hash to `base-h1`. The tests run against a copy of the tracked tree, which is the tree the build and `go mod vendor` use. It then runs the symbols gate, `tools/sdkgate`, a module of its own so that its loader (`golang.org/x/tools` v0.50.0, pinned there, test tooling only) is in no graph ddsonic builds: T-S1 holds the hook, the announcer slot and `ErrTaken` to their whitelisted uses (W0-W3, with the installer's whole form: the callback stored under that access point's lock, and tests only comparing the slot with nil), its source controls (C1-C5, three W1/W3 shape controls and K1-K5, each of which must load) must each be rejected, and T-S2 compares the public API of `ap` and `audio` with the base. Last, two behavioural mutations of the staged tree (B1, B2) must each turn their contract test red.

To change the replacement: edit a copy of the base, regenerate the patch (`diff -uN --label a/<file> --label b/<file>`), apply it to `third_party/go-librespot`, record the patch's SHA-256 and the new `active-h1` in the provenance, and run the gate. Nothing in the module cache is modified, and no developer-local checkout is used. A bump of go-librespot replaces the tree with the new version's and re-applies every patch. The release build's notices and SBOM name the replacement as modified, with its base, its patches and their hashes ([releasing.md](releasing.md#how-the-binary-is-built)); a new patch is listed there once the provenance records it. ddsonic's session code uses it since 2026-10-14 (`recovery_ddsonic.go`).


## The local dhowden/tag replacement

Since 2026-12-10 ([#38](https://github.com/DaphnisDuck/ddsonic/issues/38), owner-authorized as a bounded correction of the shared tag reader) `go.mod` replaces `github.com/dhowden/tag v0.0.0-20240417053706-3d75831295e8` (upstream commit `3d75831295e8a3dfbf59ed763169b22da6451186`) with `./third_party/dhowden-tag`, that module's own tree with its `go.mod` and `go.sum` unchanged, so the build list is the one it selects. Library scanning (`playlist/tags.go`), Volume Normalization (`player/replaygain_ddsonic.go`) and artwork (`artwork/load.go`) all read tags through it. It follows the go-librespot replacement's conventions, without that replacement's contract gate:

- `third_party/dhowden-tag.provenance`: the upstream module and version, its go.sum hashes (`base-h1`, `base-gomod-h1`), each patch in order with its SHA-256, and `active-h1`, the dirhash of the tracked tree computed locally.
- `patches/dhowden-tag/`: the changes, one unified diff each against the base, applied in order. A changed file carries a dated modification notice; the module's BSD license (`third_party/dhowden-tag/LICENSE`) is unchanged.
  - `0001-picture-data-bounded-read.patch` changes `vorbis.go` only. Before, `readPictureBlock`, which reads a FLAC PICTURE block and an Ogg `METADATA_BLOCK_PICTURE` comment, reserved the picture's stated length in full before reading it. Now it reads the picture with the module's own `readBytes`, as the module's other stated lengths already were read (ID3v2 frames, MP4 atoms, Vorbis comments, the picture's MIME type and description): at most `readBytesMaxUpfront` (10 MiB) is reserved ahead of the data, and a longer picture grows as its bytes arrive. A valid picture is read as before, and a picture cut short is an error as before. No exported symbol changes.
- `TestTagReplacementIsTheBaseWithTheRecordedPatches` (in `make test`) requires `go.mod`'s one replace line, every patch at its recorded SHA-256 with no other file in `patches/dhowden-tag`, the tracked tree to hash to `active-h1`, and the tracked tree with its patches reversed (`git apply -R`) to hash to `base-h1`, the upstream module. It needs only git and the repository.
- `make fmt` and `make fmt-check` skip `third_party/`: upstream's tree is kept byte for byte, and four of its files are not gofmt-formatted.
- The release notices and SBOM (`packaging/notices.sh`, `packaging/sbom.sh` and their `darwin-arm64` versions) allow exactly the two recorded replacements and name each as modified, with its base, its patches and their hashes ([releasing.md](releasing.md#how-the-binary-is-built)).

To change the replacement, follow [the go-librespot procedure](#the-local-go-librespot-replacement) with these paths, and run `go test -run TestTagReplacementIsTheBaseWithTheRecordedPatches .`. A bump of dhowden/tag replaces the tree with the new version's and re-applies the patch, or drops it if upstream reads the picture the same way.
