<p align="center"><img src="assets/branding/ddsonic-logo-horizontal.png" alt="ddsonic: music for your terminal" width="720"></p>

<p align="center"><img src="docs/ddsonic/images/library.png" alt="ddsonic's Track Info view in a CGA-style palette, magenta and cyan on black: the header reads ddsonic v2.0.0-rc.2, playing Paper Atlas - Night Signal from Signal Garden at 00:03 of 07:17; below it a dotted spectrum visualizer with an orange sun, the seek bar, the EQ set to Custom, the source Local and the volume at +0 dB; then the album cover, a synthwave sun over cyan waves, beside the track's title, artist, album, genre (Ambient), track number, length, source precision (24-bit integer) and path" width="900"></p>

<p align="center"><sub>The screenshot shows the 2.0.0 release candidate, ddsonic v2.0.0-rc.2, playing synthetic test media.</sub></p>

# ddsonic

**DaphnisDuck's Music Player** is a fast, terminal-first music player for Spotify, local music and internet radio. It keeps a local catalog of your libraries, so browsing and search are instant and work offline, and it brings playback, the queue, lyrics, artwork, an equalizer and visualizers for all of them into one terminal interface.

ddsonic is a fork of [cliamp](https://github.com/bjarneo/cliamp), the Winamp-inspired terminal player by Bjarne Øverli. It keeps cliamp's audio engine, equalizer and visualizers, and changes how you find your music.

**Website:** [ddsonic.app](https://ddsonic.app) · **Latest release:** [github.com/DaphnisDuck/ddsonic/releases/latest](https://github.com/DaphnisDuck/ddsonic/releases/latest) · **Install:** [Linux x86-64 and provisional macOS on Apple Silicon](#install)

```
Music
├── Spotify        Favorites · Playlists · Albums · Artists
├── Local          Favorites · Recently Played · Playlists · Albums · Artists · Discover (Genres · Surprise Me) · Folders
├── Radio          Favorites · Recently Played · Discover · Browse Stations (All Stations · Countries · Genres & Tags · CLIAMP Radio)
├── Sounds         Ambient Sounds · Generated Noise
├── Search
└── Settings       Appearance · General · Metadata & Lyrics · Music Sources · Playback · Sorting
```

## Why ddsonic

- **A few sources, done well:** a cohesive listening experience for a carefully chosen set of sources, rather than a gateway to as many services as possible.
- **Instant and offline:** your libraries live in a local catalog synced in the background, so lists open at once and browsing and search work without a network ([catalog](docs/ddsonic/catalog.md)).
- **Search as you type** across Spotify, local music and radio at once, with operators such as `artist:`, `album:` and `/regular expressions/` ([search](docs/ddsonic/search.md)).
- **Keyboard all the way:** Vim-style movement, `/` to filter a list, `P` to pin a destination, and a key bar that lists the keys that work where you are ([navigation](docs/ddsonic/navigation.md)).
- **A real player underneath:** gapless playback of compatible albums, a 10-band equalizer, visualizers, themes, lyrics and a sleep timer. Audio stays in 32-bit float through volume and the equalizer, and optional Volume Normalization applies a local file's ReplayGain tags ([playback](docs/ddsonic/playback.md), [normalization](docs/ddsonic/normalization.md)).
- **Fits your desktop:** Settings in the player, media keys through MPRIS on Linux, `ddsonic pause`, `ddsonic next` and `ddsonic status` for scripts, and album artwork in Kitty and Ghostty ([artwork](docs/ddsonic/artwork.md)).

## What it plays

| Source | What you get | What it needs |
| --- | --- | --- |
| **Spotify** | Liked Songs (as Favorites), playlists, saved albums, followed artists, and Spotify's own search | A Spotify Premium account |
| **Local files** | Favorites, albums, artists and genres from your tags, a folder browser and saved playlists | Nothing; [ffmpeg](https://ffmpeg.org/) for AAC, ALAC, Opus, WMA and AIFF |
| **Internet radio** | Favorite and recent stations; Discover's Trending, Popular, Lossless and High Quality stations and Genres & Moods; the [Radio Browser](https://www.radio-browser.info/) directory, browsable offline once downloaded; and stations you add, import or export. Codec and bitrate are what the directory reports | Nothing; tuning in, and Trending, Popular, Lossless and High Quality, need the network |

Local files and radio need no account. YouTube Music was retired in 1.2.0 ([why](docs/ddsonic/youtube.md)), and web page addresses that needed yt-dlp are refused, while direct audio and stream addresses still play ([yt-dlp](docs/ddsonic/yt-dlp.md)).

## Requirements

- **Linux on x86-64** is the supported platform: glibc 2.36 or newer, sound through ALSA. On PipeWire or PulseAudio, install `pipewire-alsa` or `pulseaudio-alsa` (`libasound2-plugins` on Debian). ddsonic is developed on Arch, CI tests it on Ubuntu, and the release workflow installs each Linux archive in a clean Debian 13 container.
- **macOS** support is provisional: Apple Silicon only, macOS 13 or later. The executable is ad-hoc signed, not notarized, and has no build attestation; a track change, stop then play, or seek while paused can begin with a moment of old audio ([#215](https://github.com/DaphnisDuck/ddsonic/issues/215)). Intel Macs and Windows are not supported.
- **Optional:** `ffmpeg`. **Terminal:** any modern one; artwork needs Kitty or Ghostty.

## Install

Download your platform's files from the [Latest release](https://github.com/DaphnisDuck/ddsonic/releases/latest) (or another on the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page), check them, and install. Arch Linux users install the same Linux x86-64 archive.

**Linux x86-64**, with `SHA256SUMS` and `ddsonic-<version>-linux-amd64.tar.gz` in the current folder:

```sh
(
  set -eu
  version=2.0.0   # the release you downloaded
  archive=ddsonic-$version-linux-amd64.tar.gz
  awk -v file="$archive" '$2 == file { print }' SHA256SUMS | sha256sum -c -
  tar -xzf "$archive"
  install -Dm755 "ddsonic-$version-linux-amd64/ddsonic" "$HOME/.local/bin/ddsonic"
  "$HOME/.local/bin/ddsonic" --version
)
```

The check stops the steps unless `SHA256SUMS` lists the archive and its checksum matches. `gh attestation verify ddsonic-<version>-linux-amd64.tar.gz --repo DaphnisDuck/ddsonic` also checks the build's provenance.

**macOS on Apple Silicon** uses `ddsonic-<version>-darwin-arm64.tar.gz`, checked against its own `SHA256SUMS-darwin-arm64`. The [install guide](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/install.md#macos-on-apple-silicon) has the checked steps for each release and the Gatekeeper limits.

The [install guide](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/install.md) also covers the application menu entry and manual page, updating, Arch Linux, building from source and moving from ddmus. Upgrading from 1.x? Read the [upgrade guide](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/upgrading.md) first: 2.0.0 changed `config.toml` and some commands.

## Quick start

```sh
ddsonic setup             # Spotify and your music folder; each is optional
ddsonic                   # open the library
```

With nothing set up, ddsonic opens with Local (your `~/Music` folder) and Radio. With Spotify set up but not signed in, open **Spotify**, press `Enter` on **Sign in to Spotify**, and finish in your browser. `ddsonic ~/Music/some-album` loads a folder into the queue.

| Key | Action |
| --- | --- |
| `j` `k` `l` `h` | Down, up, open or play, back |
| `/` | Filter the list you are in |
| `Space` | Play or pause |
| `p` `n` | Previous, next track |
| `Tab` | Switch between the library and the queue |
| `?` | The keys of the screen you are on |
| `q` | Quit |

[navigation.md](docs/ddsonic/navigation.md) has every key.

## Configuration

ddsonic reads `~/.config/ddsonic/config.toml`. `ddsonic setup` writes the parts it asks about; **Settings**, last on Music, saves each change you make there.

- **Spotify:** your own Spotify Developer app is recommended over the shared client, which is rate-limited more often ([docs/spotify.md](docs/spotify.md)). `ddsonic spotify reset` signs you out.
- **Local music:** `initial_directory`, else `$XDG_MUSIC_DIR`, else `~/Music`.
- **Radio:** your own stations in Radio → Favorites or `~/.config/ddsonic/radios.toml` ([custom stations](docs/configuration.md#custom-radio-stations)).
- **Off by default:** the NetEase lyrics fallback, which sends artist and title over unencrypted HTTP ([lyrics](docs/ddsonic/lyrics.md)), and MusicBrainz metadata enrichment ([what is sent](docs/ddsonic/musicbrainz.md#data-transmission)).

[files.md](docs/ddsonic/files.md#the-configtoml-layout) lists the keys, including artwork, the border and sync schedules.

## Documentation

| Topic | Where |
| --- | --- |
| Installing and upgrading | [install.md](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/install.md), [upgrading.md](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/upgrading.md) |
| Keys, search, the catalog and the window layout | [navigation.md](docs/ddsonic/navigation.md), [search.md](docs/ddsonic/search.md), [catalog.md](docs/ddsonic/catalog.md), [layout.md](docs/ddsonic/layout.md) |
| Playback, normalization, source precision, artwork | [playback.md](docs/ddsonic/playback.md), [normalization.md](docs/ddsonic/normalization.md), [source-precision.md](docs/ddsonic/source-precision.md), [artwork.md](docs/ddsonic/artwork.md) |
| Files, folders and `config.toml` | [files.md](docs/ddsonic/files.md) |
| Changes and known limitations of each release | [CHANGELOG.md](CHANGELOG.md), [Releases](https://github.com/DaphnisDuck/ddsonic/releases) |
| What was checked before a release | [docs/ddsonic/releases/](docs/ddsonic/releases/) |
| Security | [SECURITY.md](SECURITY.md) |

`ddsonic --help` lists every command and option. The other files in [docs/](docs/) are cliamp's own documentation, not yet adapted to ddsonic.

## Troubleshooting

- **"audio output unavailable":** ALSA cannot reach your sound server. Install `pipewire-alsa` or `pulseaudio-alsa`.
- **Some local files won't play:** AAC, ALAC, Opus, WMA and AIFF need `ffmpeg`.
- **macOS blocks the executable:** it is not notarized; install with the [install guide's steps](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/install.md#macos-on-apple-silicon), which download with `curl`.
- **Spotify says "rate limited until …":** ddsonic waits as Spotify asked, across restarts ([catalog.md](docs/ddsonic/catalog.md)).
- **The log** is `~/.config/ddsonic/ddsonic.log`; `--log-level debug` says more.

## Project status

The [Latest release](https://github.com/DaphnisDuck/ddsonic/releases/latest) is the current stable version; the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page lists every release and candidate with its notes and files. The website is [ddsonic.app](https://ddsonic.app). Going back to an older version is not supported; the catalog (`~/.local/share/ddsonic/library.db`) can always be rebuilt by a sync.

Contributions are welcome. Report bugs and suggest ideas in [Issues](https://github.com/DaphnisDuck/ddsonic/issues), ask and discuss in [Discussions](https://github.com/DaphnisDuck/ddsonic/discussions), and send documentation or code as a pull request; [development.md](docs/ddsonic/development.md) covers the architecture, building and testing, and the pull request template lists the checks.

## Lineage and thanks

ddsonic would not exist without **[Bjarne Øverli](https://github.com/bjarneo)**, who created [cliamp](https://github.com/bjarneo/cliamp), and everyone who has [contributed to it](https://github.com/bjarneo/cliamp/graphs/contributors). Nearly everything that makes ddsonic sound good is their work: the audio engine, the equalizer, the visualizers and the provider integrations. If you enjoy ddsonic, please star, use and support cliamp, and visit [cliamp.stream](https://cliamp.stream).

ddsonic adds the library, the catalog, search and the layout, and follows cliamp's development ([upstream.md](docs/ddsonic/upstream.md)). It keeps its own config and data, so both can be installed side by side. Both build on [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Lip Gloss](https://github.com/charmbracelet/lipgloss), [Beep](https://github.com/gopxl/beep) and [go-librespot](https://github.com/devgianlu/go-librespot); the catalog uses [modernc.org/sqlite](https://gitlab.com/cznic/sqlite).

## License

ddsonic's source code is MIT-licensed, the same as cliamp: see [LICENSE](LICENSE). The original copyright belongs to Bjarne Øverli.

The `ddsonic` executable is a different matter. It links [go-librespot](https://github.com/devgianlu/go-librespot), which is GPL-3.0, so the executable as a whole is distributed under **GPL-3.0** ([LICENSE-GPL-3.0](LICENSE-GPL-3.0)). Each release carries the complete corresponding source (`ddsonic-<version>-source.tar.gz`) and a `THIRD_PARTY_NOTICES` file listing everything linked in, with its license; a provisional macOS build adds the codec sources and build scripts it used (`ddsonic-<version>-darwin-arm64-build-sources.tar.gz`). [releasing.md](docs/ddsonic/releasing.md) describes the release build.

ddsonic's official channels are this repository's [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page and [ddsonic.app](https://ddsonic.app); the only official binaries are the files published on the Releases page. The Linux files of `v1.1.0`, `v1.2.0` and `v2.0.0` have a build attestation from the release workflow; their macOS files have none and cannot be reproduced from the tag alone. `v1.0.0` was built locally and has no attestation. If you distribute a modified ddsonic, please give it another name.

**Name and artwork.** The software licenses above apply to ddsonic's code, not to the ddsonic name, logo, or icon artwork. The branding assets may be redistributed with ddsonic and with packages or distributions of ddsonic, including technical transformations such as resizing, format conversion, and optimization required for packaging or presentation. This permission does not grant permission to use the ddsonic name, logo, or icons to identify a modified or unrelated project. The script that assembles the artwork, [`assets/branding/source/build.py`](assets/branding/source/build.py), is code and is MIT-licensed like the rest.

ddsonic comes with no warranty; use it at your own risk.
