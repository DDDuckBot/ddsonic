# The Spotify memory probe (Duck Amnesia)

A manual diagnostic for contributors (#168, #184). It plays Spotify tracks through ddsonic's real playback path, from `SpotifyProvider.PlaybackStreamer` through librespot's chunked reader, decryptor and native decoders to disposal, and samples process memory between tracks. It separates **native memory** held by libvorbis and libmpg123 from the **Go heap** and from what the kernel reports as RSS.

It is opt-in twice over, and nothing runs it automatically:

- It builds only with the tag `memprobe`, on Linux. `make test`, `go test ./...` and CI never compile it.
- Even when built, it skips unless `AMNESIA_ARM` is set.

It uses no account, credentials or network. Audio is the repo's synthetic fixtures (`external/spotify/testdata/FIXTURES.md`), served by a loopback HTTP server, and librespot's session and access point are stubbed. The code and its header comment are `external/spotify/amnesia_memprobe_ddsonic_test.go`.

## Prerequisites

- Linux with glibc 2.33 or later, because the probe reads `mallinfo2`. It does not build on macOS or with musl.
- cgo and the codec headers that a normal ddsonic build needs. See [development.md](development.md#build-test-and-local-workflow).
- `/proc/self/smaps_rollup`, for `pss` and `anonHuge`. For an interval `vmHWM`, writes to `/proc/self/clear_refs` must also be allowed.

## Running it

Build the test binary once, then run one arm per fresh process:

```sh
go test -c -tags memprobe -o spotify.memprobe.test ./external/spotify
cd external/spotify
AMNESIA_ARM=vorbis/eof ../../spotify.memprobe.test -test.run '^TestAmnesiaMemoryProbe$' -test.timeout 30m
```

The binary run directly has no default timeout, so pass `-test.timeout`. A pull that gets nothing audible for 20 s fails on its own.

`AMNESIA_ARM` is `codec/lifecycle`:

- **Codecs:**
  - `vorbis` and `mp3` use the native decoders.
  - `pcm` is the same Vorbis bytes through a pure-Go source, with no native decoder.
  - `none` runs the idle arm only.
- **Lifecycles:** `idle`, `eof`, `replace`, `early`, `seek`, `stop`, `discard`, `abandon` and `restart`.
- **Positive control:** `noclose` never closes the accepted decoder, which was the pre-#168 Vorbis behaviour.

The test's doc comment says what each lifecycle does.

The defaults are a short run: 50 warm-up tracks, samples at tracks 0, 100, 200 and 400, then 30 s idle. Optional settings:

| Variable | Default | Effect |
| --- | --- | --- |
| `AMNESIA_WARMUP`, `AMNESIA_MARKS`, `AMNESIA_IDLE` | `50`, `0,100,200,400`, `30` | Warm-up tracks, sample points (cumulative tracks), idle seconds |
| `AMNESIA_IDLE_EVERY` | `0` | Seconds between natural reads during the idle |
| `AMNESIA_PACE` | `0`, as fast as possible | Pull audio at this multiple of real time |
| `AMNESIA_FORCE` | `1` | `0` reads the marks as found, without a forced GC and `FreeOSMemory` |
| `AMNESIA_FIXTURE` | repo fixture | Another Ogg Vorbis file for `vorbis` or `pcm`, such as a multi-chunk one |
| `GLIBC_TUNABLES` | unset | `glibc.malloc.tcache_count=0:glibc.malloc.arena_max=1` removes allocator caches that hide small native residuals |
| `GODEBUG` | unset | `disablethp=1` for an A/B run without Go's transparent huge pages |

A smoke check that it builds and runs takes a second: `AMNESIA_WARMUP=0 AMNESIA_MARKS=0,1 AMNESIA_IDLE=0`.

## Reading the output

Every line starts with `AMN`:

- `meta`: the run's settings and environment, the fixture's SHA-256, and `vmHWMResets=ok/tried`. If not every reset worked, `vmHWM` is the peak since the process started, not since the previous sample.
- `counts`: what the tracks did. The run also fails if any stream input is not closed exactly once, any accepted decoder is left open (except in `noclose` and `pcm`), or goroutines don't settle.
- `header` and `sample`: one row per read. A `natural` read is taken as found. A `forced` read comes after GC and `FreeOSMemory`. Values are bytes, except counts.
- `slope`: bytes per track across the forced mark samples, for `cInUse`, `goLive`, `rssAnon`, `pss` and `vmRSS`.

Keep the three views of memory apart:

| View | Columns | What growth means |
| --- | --- | --- |
| Native (glibc) | `cInUse`, with `cFree`, `cArena` and `cMmap` | Forced `cInUse` growth per track is native retention, from memory the decoders didn't free. Use the tunables above before reading small slopes. Growth in `cFree` alone is allocator fragmentation |
| Go managed | `goLive`, and `goTotal` minus `goReleased` | Forced `goLive` growth per track is Go retention. A large `goTotal` minus `goReleased` that falls during idle is the GC's working set, returned by the scavenger |
| Kernel | `vmRSS`, `rssAnon`, `pss`, `anonHuge`, `vmHWM` | By itself, not a leak. RSS also counts allocator caches, Go memory not yet scavenged, and transparent huge pages that khugepaged collapses back after Go released them (a high `anonHuge`). The kernel's counters are approximate, so read `vmHWM` as about ±0.5 MiB |

To judge whether memory is retained:

- **Read the slopes.** A leak shows as a steady forced slope in `cInUse` or `goLive`. The `noclose` control shows what a real native leak looks like.
- **Compare arms.** Compare `vorbis` with `pcm` and `none/idle` to separate the native decoders from the transport and the process envelope.
- **Rule out THP.** If RSS stays up while `cInUse` and `goLive` are flat, repeat the run with `GODEBUG=disablethp=1` and compare `anonHuge`. Change THP only inside the diagnostic, never in production settings.

What earlier measurements found (Ducklab Reports `61eb740a29dc` and `dde23fef2fc8`):

- Under the tested conditions, native retention was about 50 B per track with tunables. The anonymous RSS rise came from the transient working set of chunk retention plus THP re-collapse, not from a leak.
- That is a sufficient mechanism, not a proven cause. The cause of the historical RC.1 RSS increase remains unconfirmed.
