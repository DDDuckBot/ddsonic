# Upgrading to ddsonic 2.0.0

ddsonic 2.0.0 is a major release. It changes the layout of `config.toml` and some command-line options and commands, and it does not migrate your settings for you. This page lists what to check when you upgrade from 1.x (1.2.0, 1.1.0 or 1.0.0). [CHANGELOG.md](../../CHANGELOG.md#200) has every change.

## Which build to use

| Platform | ddsonic 2.0.0 | Until then, or instead |
| --- | --- | --- |
| Linux x86-64 (glibc 2.36 or newer, ALSA) | `ddsonic-2.0.0-linux-amd64.tar.gz` from the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0), once it is published | The current stable release on the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page |
| macOS on Apple Silicon (macOS 13 or later) | `ddsonic-2.0.0-darwin-arm64.tar.gz` from the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0), once it is published, checked with `SHA256SUMS-darwin-arm64` as the [README](../../README.md#install) shows; ad-hoc signed, not notarized | The provisional [1.2.0 build](https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.2.0) |
| AUR (`ddsonic-bin`) | Planned, not in the AUR yet | — |

The [README](../../README.md#install) has the install steps. Going back to an older ddsonic after upgrading is not supported.

## 1. Back up your config

Quit ddsonic, then copy the config folder, which holds `config.toml`, your sign-ins, stations and playlists:

```sh
cp -a ~/.config/ddsonic ~/.config/ddsonic.backup-1.x
```

The catalog (`~/.local/share/ddsonic/library.db`) needs no backup: a sync rebuilds it.

## 2. Move your settings out of `[ddsonic]`

2.0.0 no longer reads the `[ddsonic]` table in any form, and does not edit your file. Until you move them, those settings are at their defaults. Most become root keys at the top of the file, before any `[section]`, and the two refresh schedules move to their source's section:

```toml
# at the top of the file, before any [section]
border = true
artwork = true

[spotify]
refresh = "6h"              # was spotify_refresh; "off" syncs only on r

[radio]
directory_refresh = "168h"  # was radio_directory_refresh; "off" checks only on r
```

[files.md](files.md#the-configtoml-layout) maps every old key to its new place and says what changes until you move it. Check these in particular:

- **Manual-only refresh.** A `spotify_refresh` or `radio_directory_refresh` of `"off"` under `[ddsonic]` no longer applies, so automatic Spotify syncs and the weekly station-directory check come back until you set `"off"` again in the new place.
- **Privacy settings.** `netease_lyrics` and `metadata_enrichment` are off until set again at the root. `artwork` is on again if you had turned it off.
- **Spotify's startup sync** now waits until the last sync is 6 hours old (it was 2 hours).

You can also change most of these in the player: **Settings**, last on Music, writes the new keys for you ([navigation.md](navigation.md)).

Other settings 2.0.0 no longer reads, and leaves in the file as written:

- `volume_min`. The volume range is fixed at −50 to +6 dB.
- The layout keys `simplified`, `expanded`, `hide_settings_pane`, `show_metadata`, `padding_horizontal` and `padding_vertical` ([files.md](files.md#retired-layout-keys)).
- The sections of cliamp's providers that ddsonic does not offer, such as `[navidrome]` and `[plex]`.
- `CLIAMP_CONFIG_DIR`. Use `DDSONIC_CONFIG_DIR` to move ddsonic's config folder.

Your home country for Radio is only what you choose in **Settings → Music Sources → Radio → Home Country** or `[radio] country`. ddsonic no longer works it out from the system timezone or locale.

## 3. Update scripts and launchers

| 1.x | 2.0.0 |
| --- | --- |
| `--vol` | `--volume` |
| `--audio-device` | `--device` (`ddsonic device list` lists the outputs) |
| `--eq-preset` | `--eq` |
| `ddsonic load NAME` | `ddsonic playlist play NAME` |
| `ddsonic shuffle`, `ddsonic repeat` with no argument (toggled) | `ddsonic shuffle toggle`, `ddsonic repeat cycle`. With no argument they now print the current mode |
| `ddsonic eq --band N <dB>`, `ddsonic visstream` | Removed. The control socket's `eq` operation and `spectrum.get` are unchanged |

The old option names are refused as unknown options, with no alias. A word that names a command now runs that command even when a file or folder of the same name is in the current folder; write `./status` or `ddsonic -- status` to play the file. `ddsonic --help` and `man ddsonic` give the current syntax.

## 4. Relearn a few keys

- `?` opens the help for the screen you are on and `H` cycles the key bar through Full, Minimal and Off. `Ctrl+K` and `Ctrl+G` are no longer ddsonic keys.
- In the Queue and Up next, `J` jumps to a time and `u` undoes the last removal or clear, in place of `Ctrl+J` and `Ctrl+Z`.
- In Search, `Shift+↑` and `Shift+↓` choose the source and `Shift+←` and `Shift+→` the type of result.
- **All Music** is gone from Music. Browse each source's own Albums and Artists, or use Search.
- `/` filters the list you are in, and `P` pins a destination to the top of Music.

[navigation.md](navigation.md#keys) has every key.
