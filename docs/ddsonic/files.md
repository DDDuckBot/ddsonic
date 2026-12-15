# ddsonic files and names

DaphnisDuck's Music Player (`ddsonic`) keeps its own files and runtime names, so it can be installed and run alongside cliamp.

| What | ddsonic | cliamp |
|---|---|---|
| Config (config.toml, playlists, history, resume, radio favorites (`radio_favorites.toml`), channel favorites (`radio_channel_favorites.toml`) and Local favorites (`local_favorites.toml`), Recently Played (`radio_recent.toml`), credentials, log, IPC socket) | `~/.config/ddsonic` | `~/.config/cliamp` |
| Data (music catalog `library.db`, Radio Browser directory `radio-directory.db`, embedded album art extracted for MPRIS) | `~/.local/share/ddsonic` | `~/.local/share/cliamp` |
| Downloaded album artwork for the info view (`artwork/`, trimmed past 100 MB) and ambient recordings for Sounds (`sounds/`, about 20 MB for all fourteen; downloaded again when played next); safe to delete | `$XDG_CACHE_HOME/ddsonic`, else `~/.cache/ddsonic` | — |
| Tracks saved with `Ctrl+S` until Track Save was retired (ddsonic no longer writes here; see below) | `~/Music/ddsonic` | `~/Music/cliamp` |
| Launcher entry and icon (from the AUR package, `make install`, or the release archive's `share/`; remove them to uninstall) | `applications/ddsonic.desktop` and `icons/hicolor/<size>/apps/ddsonic.png`, under `~/.local/share` or, from the package, `/usr/share` | `cliamp.desktop` and cliamp's icon |
| MPRIS (media keys; its `DesktopEntry` is `ddsonic`, the launcher entry above) | `org.mpris.MediaPlayer2.ddsonic` | `org.mpris.MediaPlayer2.cliamp` |
| Client name and device ID reported to Plex, Navidrome, Emby, Jellyfin and podcast servers | `ddsonic` | `cliamp` |
| PulseAudio/PipeWire stream matched when switching output device | `ddsonic` | `cliamp` |
| Config override variable | `DDSONIC_CONFIG_DIR` | `CLIAMP_CONFIG_DIR` |

All of these come from `internal/appdir/ddsonic.go` (`Name`, `ConfigDirEnv`, `DownloadsDir`); `internal/appmeta` derives its client name from `appdir.Name`.

- **Config directory order:** `DDSONIC_CONFIG_DIR`, then `$XDG_CONFIG_HOME/ddsonic`, then `~/.config/ddsonic` (on Windows without `HOME`, `%APPDATA%\ddsonic`). The config, sign-ins, IPC socket, playlists and the other files in this folder all follow it. ddsonic does not read cliamp's `CLIAMP_CONFIG_DIR`, so exporting it for cliamp never moves ddsonic's files; up to 1.2.0 it came first. Nothing is copied or moved: if you pointed `CLIAMP_CONFIG_DIR` at ddsonic's files, set `DDSONIC_CONFIG_DIR` to that folder instead.
- **File names:** the log is `ddsonic.log` and the IPC socket `ddsonic.sock` (with `ddsonic.sock.pid`). Before 1.0 they kept upstream's names, `cliamp.log` and `cliamp.sock`, and in `v1.0.0-rc.1` they were `ddmus.log` and `ddmus.sock`; a script that opens the socket by path needs the new name, and an old log can be deleted.
- **CLI subcommands:** `ddsonic pause`, `ddsonic next` and the rest talk to the ddsonic socket, so they control ddsonic and never cliamp.
- **`config.toml` must be valid TOML.** With no config file ddsonic starts on its defaults, and a valid file is read as TOML says (below). A file that is not valid TOML stops ddsonic from starting: it prints the file, the line and column, and the parser's message, exits with an error, and leaves the file exactly as it was. It never starts on the defaults in place of a file it could not read. This checks syntax only: a key or section ddsonic doesn't know is still ignored, as before, and so is a key under a section it does not read, including the retired `[ddsonic]` (see [The `config.toml` layout](#the-configtoml-layout)). What counts as malformed is what TOML says: a string or array left open, a line that is not `key = value`, a value without quotes that is not a number, `true` or `false` (`theme = Tokyo Night`), a key or section given twice. `ddsonic setup` still opens and edits such a file, and the remote commands (`ddsonic pause` and the rest) don't read the config at all.
  - **One exception, for now:** choosing an output device used to save `audio_device = <name>` without quotes, which is not TOML. That one line, exactly as ddsonic wrote it (at the top of the file before any `[section]`, `audio_device = ` and the device's name to the end of the line), is still accepted, so a config from an earlier version starts. ddsonic now writes the name in quotes; you can add them yourself. The exception will be removed in a later version.
  - **Read as TOML.** The reader is a TOML parser, so every valid form means what TOML says: a comment after a `[section]` or after a value, an array or a string over several lines, dotted and quoted keys, integers written `1_000` or `0x10`. Strings follow TOML's escapes. In double quotes a backslash starts an escape: `"C:\\Music"` is `C:\Music`, and a lone backslash that starts no escape (`"C:\Music"`) makes the file invalid. In single quotes the text is taken as it is (`'C:\Music'`). Versions before this one kept a double-quoted value's backslashes as written, so a value written with doubled backslashes (a path or a password) now has one where it had two; check such values, or put them in single quotes.
  - **What ddsonic writes into the file.** Saving a setting from the player or `ddsonic setup` changes only that setting's lines: other settings, keys ddsonic doesn't know, and comments stay as they are. A value over several lines is replaced whole by a value on one line, and a comment inside it goes with it; a comment after a value on one line is kept. A file that is not valid TOML is still edited line by line, as before, and is never replaced by the defaults. Two saves never write over each other: a save from the player and one from `ddsonic setup`, from a second ddsonic, or another setting saved at the same moment take turns through `config.toml.lock`, an empty file beside `config.toml` (beside the link, when `config.toml` is a link), and each starts from what the one before it wrote. The lock is held only while the file is read, changed and replaced, never while `ddsonic setup` checks a folder or waits for you. On Windows there is no such lock yet, so run one ddsonic at a time there while you change settings.
  - **Saved settings and their shapes.** A root setting ddsonic saves (the theme, Artwork in Track Info, Border, Auto Play, Metadata Enrichment and the others) replaces its line at the top of the file, or is added before the first `[section]` header; a setting the file holds as a table (`[artwork]`, `artwork = { … }`, `artwork.x = …`) is refused, and the file is left as it was. What `ddsonic setup` writes for Spotify goes under `[spotify]` and keeps that section's other keys, `refresh` included. A `[radio]` or `[spotify]` key may be written as a dotted key (`radio.country = "US"`) or in an inline table (`radio = { country = "US" }`) and is read the same; `ddsonic setup` refuses to edit an inline `[spotify]` table, and leaves the file as it was.
- **The socket's path has a short limit:** a Unix socket's path may be at most 107 bytes on Linux and 103 on macOS, counted in bytes, so a character outside ASCII takes two or more. `/ddsonic.sock` takes 13 of them, which leaves the config directory 94 bytes on Linux and 90 on macOS. That is a `DDSONIC_CONFIG_DIR` of 94 bytes on Linux (90 on macOS), an `XDG_CONFIG_HOME` of 86 (82 on macOS), or a `HOME` of 78 (74 on macOS). With a longer path ddsonic does not start: it prints the two lengths, the path and how many bytes to remove, and exits with an error before it creates or reads anything. `ddsonic pause`, `ddsonic status`, `ddsonic vis list`, `ddsonic remote …` and the other commands that use the socket print the same message, not "ddsonic is not running". The socket has no second location; use a shorter directory. (If no home directory can be found at all, the socket goes to the temporary directory, and the message then names `TMPDIR`.) Commands that never use the socket (`setup`, `playlist`, `history`, `theme list`) are not affected. This matters mostly for test setups that put the config deep inside a scratch directory.

## The `config.toml` layout

Upgrading from 1.x to 2.0.0? The [upgrade guide](upgrading.md) walks through this change with the other 2.0.0 config and command-line changes.

ddsonic's own settings are root keys, at the top of the file before any `[section]`, and the two synchronization schedules belong to their source's section. This layout replaced the `[ddsonic]` table, which ddsonic no longer reads in any shape: `[ddsonic]` (any capitalization), `["ddsonic"]`, its subtables, dotted keys (`ddsonic.border = false`) and an inline table (`ddsonic = { … }`). There is no alias and nothing is moved for you: ddsonic does not edit the file, a `[ddsonic]` table stays in it exactly as written, comments included, and its values have no effect. Move the lines yourself:

| Old (`[ddsonic]`) | New | Default | Notes |
|---|---|---|---|
| `border` | `border` (root) | `true` | Settings → Appearance → Border writes this root key |
| `artwork` | `artwork` (root) | `true` | Settings → Appearance → Artwork in Track Info writes this root key |
| `metadata_enrichment` | `metadata_enrichment` (root) | `false` | Settings → Metadata & Lyrics → Metadata Enrichment writes this root key; still off until you turn it on |
| `netease_lyrics` | `netease_lyrics` (root) | `false` | Still off until you turn it on; still plain HTTP ([lyrics.md](lyrics.md)) |
| `sleep_fade_seconds` | `sleep_fade_seconds` (root) | `30` | |
| `sleep_timer_presets_minutes` | `sleep_timer_presets_minutes` (root) | 15, 30, 45, 60, 90 | |
| `spotify_refresh` | `refresh` in `[spotify]` | `"6h"` (was `"2h"`) | At least `"2h"`; `"off"` or `"0s"` syncs only on `r` (`"0s"` used to sync at every start) |
| `radio_directory_refresh` | `directory_refresh` in `[radio]` | `"168h"` | At least `"24h"`; `"off"` or `"0s"` checks only on `r` |
| `youtube_refresh`, `youtube_playlists` | none | — | Retired with YouTube Music; no longer named at startup |

`volume_normalization` (root, default `"off"`; `"track"` or `"album"`) came after this layout. Settings → Playback → Volume Normalization writes it ([normalization.md](normalization.md)).

`album_sort` (root, default `"album_az"`; `"album_za"`, `"artist_az"`, `"artist_za"`, `"newest_release"`, `"oldest_release"`, `"recently_added"` or `"oldest_added"`) came after this layout too. Settings → Sorting → Albums writes it ([navigation.md](navigation.md)).

Values are read as before: a boolean or a number may also be written in quotes (`border = "false"`), and an invalid value keeps the default. `[radio] country` is unchanged. Written under `[spotify]`, `refresh` turns Spotify on like any `[spotify]` section does, so leave it out if you don't use Spotify.

Until you move them, these settings are at their defaults, with these consequences:

- **Radio directory traffic:** a `radio_directory_refresh = "off"` under `[ddsonic]` no longer applies, so the weekly check of the Radio Browser directory comes back: about a minute after startup when there is no copy yet, then once a week while ddsonic runs. Each check is a conditional request that downloads the export (about 6 MiB) only when it changed, and a failed check is retried ([catalog.md](catalog.md#the-radio-directory)). Set `directory_refresh = "off"` under `[radio]` to keep it manual.
- **Spotify syncing:** a legacy `spotify_refresh` no longer applies. Spotify syncs at startup when its last sync is older than 6 hours, which is less often than the old 2-hour default, but more often than a longer value you had set.
- **Privacy:** NetEase lyrics and metadata enrichment are off until set again at the root, so nothing goes to NetEase or MusicBrainz. Artwork in Track Info is on again if you had turned it off, so album artwork is loaded and shown again in terminals that can draw images.
- **Look and the sleep timer:** the border, the fade and the presets are back to their defaults.

The sections of cliamp's providers that ddsonic does not offer are no longer read at all: `[navidrome]`, `[lyrion]`, `[plex]`, `[jellyfin]`, `[emby]`, `[audiobookshelf]`, `[qobuz]`, `[tidal]`, `[yandex]` and `[podcast]`. ddsonic built none of those providers from the file before either, so nothing you use changes; the sections stay in the file, untouched. Servers named by environment variables (`NAVIDROME_*`, `LYRION_*`) are not built either: since #302 ddsonic builds no client from them.

## Retired layout keys

Since v2.0.0 (#302), ddsonic ignores six of cliamp's layout keys at the top of `config.toml`, whatever their values: `simplified`, `expanded`, `hide_settings_pane`, `show_metadata`, `padding_horizontal` and `padding_vertical`. ddsonic does not edit the file. The lines stay exactly as written, through every start and every save Settings makes, until you delete them. An older ddsonic still reads them.

Their settings are at the defaults: the screen has 3 columns of padding on each side and 1 row above and below. The library layout, Track Info (`i`) and the other keys are unchanged. There is no replacement key. The `--simplified` and `--expanded` start options were removed before 1.0.

## Saved tracks (Track Save, retired)

Until it was retired, `Ctrl+S` (and the control socket's `save` operation) copied the current track, when it was a downloaded temporary file, into `~/Music/ddsonic` or the folder `[downloads] directory` named in `config.toml`. ddsonic no longer saves tracks to files: `Ctrl+S` does nothing, `ddsonic remote call save` says Track Save was retired, and the socket does not offer `save`. Saving an album to your Spotify library (`S`), your local music and playlists are not affected.

- **Tracks you saved** are ordinary files and stay where they are. ddsonic does not move, rename or delete them, and they play like any local file; they show in Local when they are inside your music folder. The history, the resume position, playlists and the catalog remember each by its full path, so moving or renaming the folder breaks those entries.
- **`[downloads]` in `config.toml`** is read past: ddsonic starts as before, uses the file's other settings, and never edits or removes the section. Delete it when you like.

## Moving from ddmus (1.0.0-rc.1 and earlier)

Until `v1.0.0-rc.1` this player was called ddmus and kept its files under that name. ddsonic does not read, move or delete them: started without its own folders, it begins empty, with no settings, sign-ins or library, and the ddmus folders stay as they are. To carry everything over, quit ddmus and move the folders once:

```sh
mv -T ~/.config/ddmus ~/.config/ddsonic
mv -T ~/.local/share/ddmus ~/.local/share/ddsonic
[ -d ~/.cache/ddmus ] && mv -T ~/.cache/ddmus ~/.cache/ddsonic
```

- **Quit ddmus first.** `library.db` is an SQLite database with a write-ahead log (`library.db-wal`, `library.db-shm`); moving it while ddmus runs can lose its latest changes. `ddmus status` says whether one is running.
- **If you already started ddsonic once**, it created `~/.config/ddsonic` and `~/.local/share/ddsonic`. Remove them first: `mv -T` refuses to move onto a folder that holds anything.
- **The `[ddmus]` section is not read**, and neither is `[ddsonic]`: move its settings to the keys in [The `config.toml` layout](#the-configtoml-layout) by hand. Until then `border`, `artwork` and the Spotify refresh are at their defaults.
- **What comes along:** `config.toml`, the Spotify sign-in, radio, channel and Local favorites, playlists, history, the resume position, themes, and the catalog with everything it has synced. Nothing inside these files names the config, data or cache folders, so no file needs editing but `config.toml`.
- **Leave `~/Music/ddmus` where it is.** Tracks saved with `Ctrl+S` went there, and the history, the resume position, playlists and the catalog remember each of them by its full path; moving or renaming the folder breaks every one of those. If you do rename the folder, expect to fix those paths by hand or let them go: press `r` in Local to index the files again, and remove the stale entries from your playlists and history.
- **Leftovers to delete:** `~/.config/ddsonic/ddmus.log`, and `ddmus.sock` and `ddmus.sock.pid` if ddmus did not exit cleanly. ddsonic writes `ddsonic.log` and `ddsonic.sock`.
- **The variable** `DDMUS_CONFIG_DIR` is now `DDSONIC_CONFIG_DIR`. A script that opens the socket by path, or addresses the player over MPRIS as `org.mpris.MediaPlayer2.ddmus`, needs the new name.
- **The binary and the package:** remove the old `ddmus` executable (`~/.local/bin/ddmus` after a `make install`; `rm` it, or uninstall a locally built `ddmus-bin`). ddsonic installs as `ddsonic`, and its AUR package is `ddsonic-bin`.

To start over instead, do nothing: ddsonic starts empty, `ddsonic setup` sets up Spotify and the Local music folder, and the ddmus folders can be deleted when you no longer want them.

## Moving from omatunes (before v0.6)

Until v0.6 this player was called omatunes. It does not read or move those files either, since `~/.config/omatunes` may belong to the unrelated omatunes player. The steps are the ones above with `omatunes` in place of `ddmus` (the section header was `[omatunes]`, the variable `OMATUNES_CONFIG_DIR`, and the log `cliamp.log`). Check first that the folders are this player's: they hold `config.toml`, `library.db` and a log.

## Moving settings from cliamp

ddsonic does not read cliamp's directory. To start from your cliamp settings, copy them once:

```sh
rsync -a --exclude='*.log' --exclude='*.sock' ~/.config/cliamp/ ~/.config/ddsonic/
rsync -a ~/.local/share/cliamp/ ~/.local/share/ddsonic/
```

## Still shared

- **Spotify sign-in:**
  - A copied `spotify_credentials.json` holds the same Spotify refresh token as cliamp's. If Spotify rotates the token for one app, the other asks you to sign in again. Run `ddsonic spotify reset` for a separate sign-in.
  - Both apps use the fixed OAuth callback port `127.0.0.1:19872`, so don't sign in to both at the same moment.
- **`cliamp://` links:** ddsonic 1.0 neither registers nor handles them; they are cliamp's. If you ran `protocol register` with a version before 1.0 (as ddmus or omatunes), it wrote `cliamp-url-handler.desktop` in `$XDG_DATA_HOME/applications` (usually `~/.local/share/applications`), the same file cliamp uses. Look at its `Exec=` line: if it runs ddmus or omatunes, delete the file and run `update-desktop-database ~/.local/share/applications`. If it runs cliamp, leave it. If you use cliamp, `cliamp protocol register` writes its own entry again.

## After porting an upstream test

Upstream tests hard-code `cliamp` as a path segment under a temporary HOME. ddsonic rewrites those literals. If a port brings in new ones, re-apply the rewrite:

```sh
files=$(grep -rl --include=*_test.go -E '"\.config", "cliamp"|"Music", "cliamp"|share", "cliamp"|\.config/cliamp' . | grep -v upgrade/)
sed -i -E 's/"\.config", "cliamp"/".config", "ddsonic"/g; s/"Music", "cliamp"/"Music", "ddsonic"/g; s/("share", )"cliamp"/\1"ddsonic"/g; s#\.config/cliamp#.config/ddsonic#g' $files
```
