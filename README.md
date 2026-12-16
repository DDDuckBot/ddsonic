<p align="center"><img src="assets/branding/ddsonic-logo-horizontal.png" alt="ddsonic: music for your terminal" width="720"></p>

<p align="center"><img src="docs/ddsonic/images/library.png" alt="ddsonic 2.0.0-rc.2 playing a local FLAC track: the visualizer above the seek bar, equalizer and volume, and Track Info with the track's title, artist, album, genre, track number, length and its source precision, 24-bit integer" width="900"></p>

# ddsonic

**DaphnisDuck's Music Player** is a fast, terminal-first music player for Spotify, local music and internet radio. It keeps a local catalog of your libraries, so browsing and search are instant and work offline, and it brings playback, the queue, lyrics, artwork, an equalizer and visualizers for all of them into one terminal interface.

ddsonic is a fork of [cliamp](https://github.com/bjarneo/cliamp), the Winamp-inspired terminal player by Bjarne Øverli. It keeps cliamp's audio engine, equalizer and visualizers, and changes how you find your music.

**ddsonic 2.0.0, Radio Duck,** is the release this page describes. Its downloads are for Linux x86-64 and for macOS on Apple Silicon (ARM64). Until 2.0.0 is published on the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page, its files cannot be downloaded, and the current stable release is **ddsonic 1.2.0**, published on 2026-12-05 ([release notes and downloads](https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.2.0)), with a build for Linux x86-64 and a provisional build for macOS on Apple Silicon. An AUR package is planned but not in the AUR yet. Upgrading from 1.x? Read the [upgrade guide](docs/ddsonic/upgrading.md) first: 2.0.0 changes `config.toml` and some commands. YouTube Music, part of 1.1.0, was retired in 1.2.0 ([why, and what happens to your files](docs/ddsonic/youtube.md)).

```
Music
├── Spotify        Favorites · Playlists · Albums · Artists
├── Local          Favorites · Recently Played · Playlists · Albums · Artists · Discover (Genres · Surprise Me) · Folders
├── Radio          Favorites · Recently Played · Discover · Browse Stations (All Stations · Countries · Genres & Tags · CLIAMP Radio)
├── Sounds         Ambient Sounds · Generated Noise
├── Search
└── Settings       Appearance · General · Metadata & Lyrics · Music Sources · Playback · Sorting
```

Each source has its own entry. Search (at Music) finds music across all of them, each source in its own tab, and `/` in a list (Artists, Albums, a station list, the queue) filters it in place. `P` pins a destination you use often to the top of Music, and `?` lists the keys that work on the screen you are on.

## Why ddsonic

- **A few sources, done well.** ddsonic is a thoughtfully designed, cohesive listening experience for a carefully chosen set of sources, with the depth, reliability and sound quality each deserves, rather than a gateway to as many services as possible.
- **Your music in one terminal.** Browse Spotify, local music and internet radio without leaving ddsonic.
- **Instant and offline.** Your libraries are kept in a local catalog and synced in the background, so lists open at once and browsing and search work without a network. ([catalog](docs/ddsonic/catalog.md))
- **Search as you type.** Search (at Music) searches your Spotify library, your local music and your radio stations at once, with operators such as `artist:` and `album:` and `/regular expressions/`, and shows one source's results at a time, narrowed by type if you like: `Shift+↑` `Shift+↓` choose the source and `Shift+←` `Shift+→` the type. Rows at the end of a tab search Spotify itself or the radio station directory. ([search](docs/ddsonic/search.md))
- **Keyboard all the way.** Vim-style movement, consistent navigation keys, and a bar at the bottom that lists exactly the keys that work where you are. ([navigation](docs/ddsonic/navigation.md))
- **A real player underneath.** Gapless playback of compatible albums, a 10-band equalizer with presets, spectrum visualizers, themes, lyrics, playback speed, shuffle and repeat, all inherited from cliamp, plus a sleep timer that fades the music out before it pauses. Audio stays in 32-bit float through volume and the equalizer, volume changes ramp instead of clicking, and Volume Normalization applies a local file's ReplayGain tags, by track or by album, when you turn it on ([playback](docs/ddsonic/playback.md), [normalization](docs/ddsonic/normalization.md)).
- **Settings in the player.** Settings, last on Music, sets playback, source visibility and refresh, themes, keyboard hints and the order Albums opens in, and saves each change to `config.toml` ([navigation](docs/ddsonic/navigation.md)).
- **Fits your desktop.** Media keys and desktop widgets work through MPRIS, and `ddsonic pause`, `ddsonic next`, `ddsonic status` and friends control the running player from a script or a keybinding.
- **Album artwork** beside a track's details, in Kitty and Ghostty. ([artwork](docs/ddsonic/artwork.md)) Track Info also shows the sample precision a local WAV or FLAC file declares ([source precision](docs/ddsonic/source-precision.md)).

## What it plays

| Source | What you get | What it needs |
| --- | --- | --- |
| **Spotify** | Liked Songs (as Favorites), playlists, saved albums, followed artists, and Spotify's own search | A Spotify Premium account |
| **YouTube Music** | Retired: nothing is synced or played, and YouTube addresses are refused ([why, and your files](docs/ddsonic/youtube.md)) | — |
| **Local files** | Favorite tracks and albums, albums, artists and genres from the tags in your music folder, a folder browser that lists playable audio files (`f` shows every file), and saved playlists | Nothing; [ffmpeg](https://ffmpeg.org/) for AAC, ALAC, Opus, WMA and AIFF files |
| **Internet radio** | Your favorite and recently played stations; Discover's Trending, Popular, Lossless and High Quality stations and Genres & Moods; the [Radio Browser](https://www.radio-browser.info/) directory by country or tag, which you can browse offline once it is downloaded; cliamp's radio channels; and stations you add yourself, or import from and export to a station file. Codec and bitrate are what the directory reports | Nothing; tuning in, and Trending, Popular, Lossless and High Quality, need the network |

Local files and radio need no account at all. cliamp's other sources (Navidrome, Plex, Jellyfin, SoundCloud, podcasts and more) and its Lua plugins are not part of ddsonic. ddsonic no longer uses yt-dlp: web page addresses such as SoundCloud or Bandcamp pages are refused, while direct audio and stream addresses still play ([why, and your files](docs/ddsonic/yt-dlp.md)).

## Requirements

- **Linux on x86-64** is the supported platform, and has a 2.0.0 download. ddsonic is developed and used on Arch. The project's CI builds and tests it on Ubuntu. Releases are built by the project's Release workflow in its pinned build image, which installs each archive in a clean Debian 13 container; the 1.2.0 release was tested on Arch and Debian 13.
- **macOS** support is provisional, and for Apple Silicon only (Darwin arm64, macOS 13 or later). 2.0.0 is planned with an Apple Silicon download, to be built from the release tag by the project's Apple Silicon release workflow, as 1.2.0's was. Before release, the owner ran 11 physical checks on one Apple Silicon Mac with a local, release-format build of the 2.0.0 candidate, made from a disposable local tag; all 11 passed, with the known limitation below heard on a track change while paused. These owner checks are not a full native qualification, and they do not cover the 2.0.0 release build, which is to be made from the tag afterwards and needs its own checks. Like 1.2.0's, the 2.0.0 executable is to be ad-hoc signed, not signed with an Apple Developer ID or notarized, with no build attestation. Until 2.0.0 is published, use the 1.2.0 build. The 1.2.0 release has a provisional build for Apple Silicon, built by the release tag's Apple Silicon workflow, where the packaged executable passed a version check on a GitHub-hosted Mac. Its hand checks are those of the release candidate: the 1.2.0-rc.1 package was accepted on one physical Apple Silicon Mac, including a pass of the footer check, and 1.2.0's production code is unchanged from rc.1. The 1.2.0 build itself was not played on a physical Mac. It is ad-hoc signed, not signed with an Apple Developer ID or notarized, and has no build attestation; [Install](#install) says how to install it. Intel Macs are not supported and have no release build. An informational macOS CI job runs on GitHub-hosted Apple Silicon runners; it is not a required check, and some validation-tooling tests that need the Linux development shell are skipped there. This is not a statement of broad macOS support. A known macOS limitation: a track started, a stop then play, or a seek made while paused can begin with a moment of old audio ([docs/ddsonic/playback.md](docs/ddsonic/playback.md), [#215](https://github.com/DaphnisDuck/ddsonic/issues/215)). It is an accepted limitation in 1.2.0 and 2.0.0.
- **Windows** is not supported.
- **Sound** through ALSA. On PipeWire or PulseAudio, install `pipewire-alsa` or `pulseaudio-alsa` (`libasound2-plugins` on Debian).
- **Optional:** `ffmpeg`, as in the table above. ddsonic does not install it.
- **Terminal:** any modern terminal. Artwork needs Kitty or Ghostty; everywhere else, and inside tmux, ddsonic works the same without it.

## Install

**Release build**

Download `ddsonic-<version>-linux-amd64.tar.gz` and `SHA256SUMS` from the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page, where release candidates are marked "Pre-release". Once 2.0.0 is published, its files are `ddsonic-2.0.0-linux-amd64.tar.gz` and `SHA256SUMS` on the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0); until then, the current stable files are on the [1.2.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.2.0) and install the same way. The Linux build is for x86-64 (glibc 2.36 or newer; it needs only ALSA and glibc from your system). On an Apple Silicon Mac, follow the macOS steps below instead. On Linux, check the download and install it in a POSIX shell, with `version` set to the release you downloaded (with the [GitHub CLI](https://cli.github.com/), `gh attestation verify ddsonic-<version>-linux-amd64.tar.gz --repo DaphnisDuck/ddsonic` also checks the build's provenance):

```sh
(
  set -eu
  version=2.0.0   # or 1.2.0, until 2.0.0 is published
  archive=ddsonic-$version-linux-amd64.tar.gz
  awk -v file="$archive" '$2 == file { print }' SHA256SUMS | sha256sum -c -
  tar -xzf "$archive"
  install -Dm755 "ddsonic-$version-linux-amd64/ddsonic" "$HOME/.local/bin/ddsonic"
  "$HOME/.local/bin/ddsonic" --version
)
```

The check stops the steps unless `SHA256SUMS` lists the archive and its checksum matches.

The archive also holds a launcher entry and ddsonic's icon in `share/`. To have ddsonic in your application menu, copy them and point the entry at the executable you installed:

```sh
cp -r ddsonic-*-linux-amd64/share/. ~/.local/share/
sed -i "s|^Exec=ddsonic\$|Exec=\"$HOME/.local/bin/ddsonic\"|" ~/.local/share/applications/ddsonic.desktop
```

The entry as shipped starts `ddsonic` from the `PATH` of your desktop session, which often lacks `~/.local/bin`; the second line gives it the full path, in quotes so that a space in it is harmless. (If your home folder's name holds a `$`, a quote, a backtick, a backslash or a `%`, edit the `Exec=` line by hand: the [Desktop Entry rules](https://specifications.freedesktop.org/desktop-entry-spec/latest/exec-variables.html) say how each is written.)

**macOS on Apple Silicon.** On an Apple Silicon Mac (macOS 13 or later; Intel Macs have no build), install the release's `ddsonic-<version>-darwin-arm64.tar.gz` into a new folder of your own, in Terminal (zsh, bash or sh; no `sudo`). The files are downloaded into a new, empty temporary folder. Each step runs only if the previous one succeeded. `mkdir` without `-p` refuses a folder that already exists, so nothing is overwritten, and an existing ddsonic install and your `PATH` are left alone. If any step fails, stop: do not retry over the same folder.

*2.0.0*, once it is published on the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0). Until then these files do not exist; use the 1.2.0 steps further down.

```sh
dl=$(mktemp -d "${TMPDIR:-/tmp}/ddsonic-dl.XXXXXX") && cd "$dl" &&
base=https://github.com/DaphnisDuck/ddsonic/releases/download/v2.0.0 &&
curl -fL --proto '=https' \
  -O "$base/ddsonic-2.0.0-darwin-arm64.tar.gz" \
  -O "$base/ddsonic-2.0.0-darwin-arm64-sbom.cdx.json" \
  -O "$base/ddsonic-2.0.0-darwin-arm64-THIRD_PARTY_NOTICES.txt" \
  -O "$base/ddsonic-2.0.0-darwin-arm64-build-sources.tar.gz" \
  -O "$base/SHA256SUMS-darwin-arm64" &&
[ "$(awk 'NF == 2 && length($1) == 64 && $1 !~ /[^0-9a-f]/ { print $2; next }
          { print "invalid line" }' SHA256SUMS-darwin-arm64 | LC_ALL=C sort)" = \
  "$(printf '%s\n' ddsonic-2.0.0-darwin-arm64.tar.gz \
      ddsonic-2.0.0-darwin-arm64-sbom.cdx.json \
      ddsonic-2.0.0-darwin-arm64-THIRD_PARTY_NOTICES.txt \
      ddsonic-2.0.0-darwin-arm64-build-sources.tar.gz | LC_ALL=C sort)" ] &&
shasum -a 256 -c SHA256SUMS-darwin-arm64 &&
prefix="$HOME/ddsonic-2.0.0-darwin-arm64" &&
mkdir -m 700 "$prefix" &&
tar -xzf ddsonic-2.0.0-darwin-arm64.tar.gz -C "$prefix" &&
"$prefix/ddsonic-2.0.0-darwin-arm64/ddsonic" --version
```

The chain stops unless `SHA256SUMS-darwin-arm64` lists exactly these four files, each once and nothing else, and the check must report `OK` for all four. `--version` must print exactly `ddsonic version v2.0.0 (commit …)`, with the full commit that the `v2.0.0` tag on the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0) points to. `RELEASE-MANIFEST.json` in the archive records the build's provenance: that commit, the executable's SHA-256, and the toolchain and codec sources it was built with. The complete corresponding source is `ddsonic-2.0.0-source.tar.gz` on the same release; the codec sources and build scripts of the macOS build are in `ddsonic-2.0.0-darwin-arm64-build-sources.tar.gz`, its notices in `ddsonic-2.0.0-darwin-arm64-THIRD_PARTY_NOTICES.txt` and its SBOM in `ddsonic-2.0.0-darwin-arm64-sbom.cdx.json`.

*1.2.0*, the current stable release until 2.0.0 is published. Its provisional build has 1.2.0's features and behavior, not the 2.0.0 ones this page describes.

```sh
dl=$(mktemp -d "${TMPDIR:-/tmp}/ddsonic-dl.XXXXXX") && cd "$dl" &&
base=https://github.com/DaphnisDuck/ddsonic/releases/download/v1.2.0 &&
curl -fL --proto '=https' \
  -O "$base/ddsonic-1.2.0-darwin-arm64.tar.gz" \
  -O "$base/ddsonic-1.2.0-darwin-arm64-sbom.cdx.json" \
  -O "$base/ddsonic-1.2.0-darwin-arm64-THIRD_PARTY_NOTICES.txt" \
  -O "$base/ddsonic-1.2.0-darwin-arm64-build-sources.tar.gz" \
  -O "$base/SHA256SUMS-darwin-arm64" &&
[ "$(shasum -a 256 SHA256SUMS-darwin-arm64 | cut -d ' ' -f 1)" = 5eb52041ae1304e136a995fba4527e5b2fad64d1272f49c0e41bfbf7f8d01997 ] &&
shasum -a 256 -c SHA256SUMS-darwin-arm64 &&
prefix="$HOME/ddsonic-1.2.0-darwin-arm64" &&
mkdir -m 700 "$prefix" &&
tar -xzf ddsonic-1.2.0-darwin-arm64.tar.gz -C "$prefix" &&
"$prefix/ddsonic-1.2.0-darwin-arm64/ddsonic" --version
```

The chain stops unless `SHA256SUMS-darwin-arm64` itself has the SHA-256 shown, and the check must report `OK` for all four files. `--version` must print exactly:

```
ddsonic version v1.2.0 (commit ba01357d6134855f5db5ada1b5c67b9e570cad3d)
```

The executable is then `~/ddsonic-<version>-darwin-arm64/ddsonic-<version>-darwin-arm64/ddsonic`; run it by that path, or add its folder to your `PATH` yourself. The macOS files have no build attestation, so `gh attestation verify` does not cover them, and they cannot be reproduced from the tag alone. The executable is ad-hoc signed, not signed with an Apple Developer ID or notarized, so Gatekeeper does not recognise it, and a copy downloaded with a browser may be quarantined and blocked; these steps download with `curl`. They do not give a way around Gatekeeper.

To update, install a newer release's archive the same way. ddsonic does not update itself; `ddsonic update-check` says whether a newer stable release is published. Before upgrading from 1.x to 2.0.0, read the [upgrade guide](docs/ddsonic/upgrading.md).

**AUR**

An AUR package, `ddsonic-bin`, is planned; it is not in the AUR yet.

**From source**

You need [Go](https://go.dev/dl/) 1.26.6 or later, a C compiler, `pkg-config`, and the ALSA and codec headers:

```sh
# Debian/Ubuntu
sudo apt install build-essential pkg-config libasound2-dev libflac-dev libvorbis-dev libogg-dev libmpg123-dev
# Arch
sudo pacman -S base-devel alsa-lib flac libvorbis libogg mpg123
```

Go 1.26.6 is the compatibility floor `go.mod` declares. Releases are built and qualified with Go 1.27.5, the version `mise.toml` pins.

```sh
git clone https://github.com/DaphnisDuck/ddsonic.git
cd ddsonic
make install            # builds ./ddsonic and installs it to ~/.local/bin/ddsonic
```

`make install` also adds a launcher entry and ddsonic's icon under `~/.local/share`, so ddsonic appears in your application menu and opens in a terminal.

To update, `git pull && make install`. The same [upgrade guide](docs/ddsonic/upgrading.md) applies when your checkout moves from 1.x to 2.0.0.

Build with `make build` or `make install`. A plain `go build` or `go install .` names the executable `cliamp`, because ddsonic keeps cliamp's Go module path; `go build -o ddsonic .` is the plain Go equivalent.

**Coming from ddmus**

ddsonic was called ddmus until its first release candidate. `v1.0.0-rc.1` was published under that name and stays as it was: its files are `ddmus-1.0.0-rc.1-…`, its executable is `ddmus`, and it keeps its files in `ddmus` folders. To bring those over to ddsonic, see [moving from ddmus](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/files.md#moving-from-ddmus-100-rc1-and-earlier).

## Quick start

```sh
ddsonic setup             # Spotify and your music folder; each is optional
ddsonic                   # open the library
```

With nothing set up, ddsonic still opens with Local (your `~/Music` folder) and Radio. With Spotify set up and not signed in yet, the library's heading reads `Spotify sign-in required`: open **Spotify**, press `Enter` on **Sign in to Spotify**, and finish in your browser. Your library syncs as soon as you have signed in. You can also start with files: `ddsonic ~/Music/some-album` loads a folder into the queue.

In the library:

| Key | Action |
| --- | --- |
| `j` `k` | Move down, up |
| `l` `Enter` | Open, or play |
| `h` `Esc` | Back (never quits) |
| `g` `G` | Top, bottom |
| `/` | Filter the list you are in |
| `S` | Change the order of the list, where it sorts |
| `P` | Pin a destination to the top of Music, or unpin it |
| `Space` | Play or pause |
| `p` `n` | Previous, next track |
| `Tab` | Switch between the library and the queue |
| `r` | Sync the source you're browsing |
| `Z` | Sleep timer: 15, 30, 45, 60, 90 minutes (configurable), off |
| `?` | Help: the keys of the screen you are on |
| `H` | Key bar: Full, Minimal, Off |
| `q` | Quit, from any screen |

Choosing a track plays its album or playlist from that track. `Tab` shows the queue, where you can shuffle, repeat, reorder, open Track Info (`i`) and lyrics (`y`), and change the equalizer, visualizer and speed. In the queue, Enter plays the selected track, `/` filters, `r` cycles repeat, `x` removes a track and `X` clears the whole queue; `u` brings it back until the queue next changes. The sleep timer (`Z`) shows the time left in the header, fades the music out (30 seconds by default; `sleep_fade_seconds` in `config.toml` sets it) and then pauses; `Space` resumes. In Local > Folders, `f` switches between audio files only and every file. Where you are typing (search, the queue filter), letters such as `q` are text. Every screen lists its keys at the bottom; the complete tables are in [docs/ddsonic/navigation.md](docs/ddsonic/navigation.md).

## Configuration

ddsonic reads `~/.config/ddsonic/config.toml`. `ddsonic setup` writes the parts it asks about and leaves the rest of the file alone.

- **Spotify:** `ddsonic setup` offers a choice between your own Spotify Developer app, which is recommended, and a shared client that is rate-limited more often. [docs/spotify.md](docs/spotify.md) shows how to create the app. `ddsonic spotify reset` signs you out.
- **YouTube Music** was retired: its settings are ignored, and [docs/ddsonic/youtube.md](docs/ddsonic/youtube.md) says what happens to them.
- **Local music:** one folder is indexed: `initial_directory` in `config.toml`, else `$XDG_MUSIC_DIR`, else `~/Music`. Only changed files are reread at each start.
- **Radio:** add your own stations with `a` in Radio → Favorites, and edit or remove them there with `e` and `x`, or in `~/.config/ddsonic/radios.toml`; see [Custom Radio Stations](docs/configuration.md#custom-radio-stations).
- **Lyrics:** looked up on LRCLIB over HTTPS. The NetEase fallback is off by default because it sends the artist and title over unencrypted HTTP; `netease_lyrics = true` at the top of `config.toml` turns it on. Without it, "No lyrics found" can mean a song's lyrics are only on NetEase; "Lyrics service unavailable" means LRCLIB could not be reached, and `r` in the lyrics view tries again ([lyrics](docs/ddsonic/lyrics.md)).
- **Metadata enrichment:** off by default. `metadata_enrichment = true` at the top of `config.toml` has Track Info look up the track playing on MusicBrainz and show a verified release's Cover Art Archive front cover or, for a station whose song names its album, with artwork on, the album's representative cover (the station's artist, title and album go to MusicBrainz, the album's release group ID to the Cover Art Archive), in memory only; Spotify tracks are never sent ([what is sent](docs/ddsonic/musicbrainz.md#data-transmission)).
- **Artwork, the border, and how often sources sync:**

  ```toml
  # at the top of the file, before any [section]
  artwork = true
  border = true

  [spotify]
  # how old the last sync may get before the next start syncs again; at least "2h", or "off" (only on r)
  refresh = "6h"

  [radio]
  # how often the station directory is checked; at least "24h", or "off" (only on r)
  directory_refresh = "168h"
  ```

  The file is TOML: a comment may follow a value on its line (`border = true # framed`). The `[ddsonic]` table of earlier versions is no longer read; [docs/ddsonic/files.md](docs/ddsonic/files.md#the-configtoml-layout) maps its settings to these keys and says what changes until you move them.

## Documentation

| Topic | Where |
| --- | --- |
| Navigation and every key | [docs/ddsonic/navigation.md](docs/ddsonic/navigation.md) |
| Search and its query language | [docs/ddsonic/search.md](docs/ddsonic/search.md) |
| The catalog: what is stored, when it syncs, Spotify rate limits | [docs/ddsonic/catalog.md](docs/ddsonic/catalog.md) |
| Upgrading from 1.x to 2.0.0 | [docs/ddsonic/upgrading.md](docs/ddsonic/upgrading.md) |
| Playback, Volume Normalization and source precision | [docs/ddsonic/playback.md](docs/ddsonic/playback.md), [docs/ddsonic/normalization.md](docs/ddsonic/normalization.md), [docs/ddsonic/source-precision.md](docs/ddsonic/source-precision.md) |
| YouTube Music's retirement, and your files | [docs/ddsonic/youtube.md](docs/ddsonic/youtube.md) |
| Album artwork and terminals | [docs/ddsonic/artwork.md](docs/ddsonic/artwork.md) |
| How ddsonic uses the window | [docs/ddsonic/layout.md](docs/ddsonic/layout.md) |
| Files and folders, running beside cliamp, moving from ddmus (1.0.0-rc.1 and earlier) | [docs/ddsonic/files.md](docs/ddsonic/files.md) |
| 2.0.0: what changed, known limitations, before upgrading | [CHANGELOG.md](CHANGELOG.md#200) |
| 1.2.0: release notes, known limitations, files and checksums | [1.2.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.2.0) |
| 1.2.0: what was checked before release | [docs/ddsonic/releases/v1.2.0.md](docs/ddsonic/releases/v1.2.0.md) |
| Release history | [CHANGELOG.md](CHANGELOG.md) |
| Reporting a security problem | [SECURITY.md](SECURITY.md) |

`ddsonic --help` lists every command and option. For contributors, [docs/ddsonic/development.md](docs/ddsonic/development.md) covers the architecture, the fork rules, building and testing.

The other files in [docs/](docs/) are cliamp's own documentation, not yet adapted to ddsonic. Read `ddsonic` and `~/.config/ddsonic` where they say `cliamp` and `~/.config/cliamp`. Some still apply in part:

- [Audio settings](docs/audio-quality.md).
- [Themes](docs/themes.md): the theme files and settings apply. Choose a theme with `--start-theme` or `ddsonic theme`; the `t` picker described there is not in ddsonic.
- [Local playlists](docs/playlists.md): the file format and the `ddsonic playlist` commands apply, and `ddsonic playlist play NAME` plays one in the running player (cliamp's `load`). The playlist-manager keys described there do not.
- [Remote control](docs/remote-control.md): applies, except the `mono` and `save` operations and the plugin operations, which ddsonic does not have.

Their pages on other providers, plugins, headless mode and keybindings describe cliamp, not ddsonic.

## Troubleshooting

- **"audio output unavailable":** ALSA cannot reach your sound server. Install `pipewire-alsa` or `pulseaudio-alsa`.
- **Some local files won't play:** AAC, ALAC, Opus, WMA and AIFF need `ffmpeg`.
- **"YouTube and YouTube Music were retired from ddsonic":** a YouTube address or setting reached ddsonic; see [docs/ddsonic/youtube.md](docs/ddsonic/youtube.md).
- **Spotify says "rate limited until …":** Spotify has asked ddsonic to wait. Until that time ddsonic sends Spotify's Web API nothing, so syncs, searches and album opens fail at once; a failed sync retries when the wait ends, and the wait is kept across restarts. "quota exceeded (no reset time given)" pauses automatic sync until a sync you start with `r` (or signing in) succeeds. See [docs/ddsonic/catalog.md](docs/ddsonic/catalog.md).
- **The log** is `~/.config/ddsonic/ddsonic.log`; `--log-level debug` says more.

## Project status

Until ddsonic 2.0.0 is published, the current stable release is ddsonic 1.2.0, published on 2026-12-05; its [release page](https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.2.0) has the notes, the known limitations (among them Spotify memory use in long sessions, and on macOS a moment of old audio after a change made while paused) and the files, and its [release record](docs/ddsonic/releases/v1.2.0.md) says what was checked. 2.0.0 is for Linux x86-64 and macOS on Apple Silicon; its changes and known limitations are in [CHANGELOG.md](CHANGELOG.md#200). 1.1.0 was published on 2026-11-19, and the first stable release, 1.0.0, on 2026-10-31. Release candidates and releases are listed on the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page, and [CHANGELOG.md](CHANGELOG.md) says what each changes. The project's website is [ddsonic.app](https://ddsonic.app); this repository holds the code, the issues and the releases. From 1.0 on, a newer 1.x opens the config and catalog of an older one. 2.0.0 no longer reads the `[ddsonic]` table of a 1.x `config.toml`, so move those settings as the [upgrade guide](docs/ddsonic/upgrading.md) describes. Going back to an older version is not supported. The catalog (`~/.local/share/ddsonic/library.db`) can always be deleted and rebuilt by a sync; your sign-ins and settings live in `~/.config/ddsonic`.

ddsonic is maintained by one person. Bug reports are welcome in [Issues](https://github.com/DaphnisDuck/ddsonic/issues), which is also where planned and proposed work is tracked.

## Lineage and thanks

ddsonic would not exist without **[Bjarne Øverli](https://github.com/bjarneo)**, who created [cliamp](https://github.com/bjarneo/cliamp), and everyone who has [contributed to it](https://github.com/bjarneo/cliamp/graphs/contributors). Nearly everything that makes ddsonic sound good is their work: the audio engine, the equalizer, the visualizers and the provider integrations. If you enjoy ddsonic, please star, use and support cliamp, and visit cliamp's website, [cliamp.stream](https://cliamp.stream).

ddsonic adds the library, the catalog, search and the layout on top, and follows cliamp's development: see [docs/ddsonic/upstream.md](docs/ddsonic/upstream.md). It keeps its own config, data and media-key name, so both can be installed side by side.

Both build on [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Lip Gloss](https://github.com/charmbracelet/lipgloss), [Beep](https://github.com/gopxl/beep) and [go-librespot](https://github.com/devgianlu/go-librespot); the catalog uses [modernc.org/sqlite](https://gitlab.com/cznic/sqlite).

## License

ddsonic's source code is MIT-licensed, the same as cliamp: see [LICENSE](LICENSE). The original copyright belongs to Bjarne Øverli.

The `ddsonic` executable is a different matter. It links [go-librespot](https://github.com/devgianlu/go-librespot), which is GPL-3.0, so the executable as a whole is distributed under **GPL-3.0** ([LICENSE-GPL-3.0](LICENSE-GPL-3.0)). Each release carries the complete corresponding source (for 1.2.0, `ddsonic-1.2.0-source.tar.gz`) and a `THIRD_PARTY_NOTICES` file listing everything linked in, with its license; a provisional macOS build adds the codec sources and build scripts it used (`ddsonic-1.2.0-darwin-arm64-build-sources.tar.gz`). [docs/ddsonic/releasing.md](docs/ddsonic/releasing.md) describes the release build.

The only official binaries are those published on this repository's [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page, and the AUR package `ddsonic-bin` built from them once it exists. The Linux files of `v1.2.0` and `v1.1.0` have a build attestation from the release workflow. Their macOS files have none and cannot be reproduced from the tag alone. `v1.0.0` has no build attestation: it was built locally, not by the release workflow, and its release page says which source it was built from. If you distribute a modified ddsonic, please give it another name.

**Name and artwork.** The software licenses above apply to ddsonic's code, not to the ddsonic name, logo, or icon artwork. The branding assets may be redistributed with ddsonic and with packages or distributions of ddsonic, including technical transformations such as resizing, format conversion, and optimization required for packaging or presentation. This permission does not grant permission to use the ddsonic name, logo, or icons to identify a modified or unrelated project. The script that assembles the artwork, [`assets/branding/source/build.py`](assets/branding/source/build.py), is code and is MIT-licensed like the rest.

ddsonic comes with no warranty; use it at your own risk.
