# Changelog

Notable changes to ddsonic (DaphnisDuck's Music Player). The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). Within 1.x, a newer ddsonic opens an older config and catalog; going back to an older ddsonic is not supported.

ddsonic is a fork of [cliamp](https://github.com/bjarneo/cliamp). Versions before 0.6 were released as omatunes, and 0.6 up to the candidate 1.0.0-rc.1 as ddmus; their entries below keep the name they were released under.

## [Unreleased]

### Added
- Radio → Discover has **Popular Stations**: the station directory's 1000 most-voted stations, opening Most Popular. The local copy of the directory keeps no votes, so opening the list asks Radio Browser once, in one request, with the usual 10-second limit per request, mirrors included. `S` sorts the stations already listed and asks nothing again. When the directory sent 1000 stations the list says "Limited to 1000 stations". Trending Stations is unchanged, still the 50 most trending.
- Radio → Discover has **Lossless** and **High Quality**. Lossless lists the stations Radio Browser reports as FLAC. High Quality lists those it reports as Opus at 128 kbps or more, or MP3 at 256 kbps or more. AAC is not listed, because the directory does not report the AAC profile. Each list makes at most two directory requests (one for Lossless, two for High Quality) of up to 100 stations each, and only when you open it. The result is kept for 30 minutes, or until the radio pane is refreshed (`Ctrl+R`). Each list says above its stations, in one line, that the codec is the directory's report and no stream has been checked; a list a reply filled says so (`Limited to 100 stations`, and for High Quality `Limited to 100 stations per codec`). The thresholds are in [navigation](docs/ddsonic/navigation.md).
- Radio → Discover has **Genres & Moods** once the station directory has been imported. It is read from the local copy, A–Z, and opening it makes no network request. It keeps musical **Genres** (Ambient, Jazz, Lounge, Rock and so on) apart from listening **Moods**: Chill, Focus, Meditation, Relaxation and Sleep. A station tagged for several can appear in each. Each entry names the exact tags it lists. Genres & Tags is unchanged.
- Radio → Favorites imports and exports stations. `I` asks for a station file (`.toml` with `[[station]]` sections, `.m3u`, `.m3u8` or `.pls`) and adds its new stations as your own, at the end of `radios.toml`, in one save; a stream Favorites already lists, or one the file repeats, is skipped, and an entry that is no direct `http` or `https` stream is left out. `E` writes the stations Favorites lists to a new `.toml` (shaped like `radios.toml`) or `.m3u` file, never over an existing one; an address's user name, password, token, key or signature query fields (streaming signatures and Subsonic sign-in fields included) are left out, and favorite channels are not exported. An HLS playlist is refused as an import. Both report counts only. Nothing is fetched.
- **Settings**, last on the Music root, with **Artwork in Track Info**. Enter turns it on or off. The change applies at once and is saved as the root `artwork` key in `config.toml`, changing only that line and keeping your comments and other settings. If the save fails, the setting stays as it was and the status line says why.
- **Settings → Metadata Enrichment**, off by default, turns `metadata_enrichment` on and off while ddsonic runs. Before turning it on, it asks, saying what is sent: artist and title to MusicBrainz, a verified release ID to the Cover Art Archive, the album kept on this machine, and never Spotify tracks; only `y` turns it on. Turning it off asks nothing and stops at once: lookups and covers on their way are cancelled and nothing more is sent. Either way the change is saved to that line alone; a failed save leaves it off. See [docs/ddsonic/musicbrainz.md](docs/ddsonic/musicbrainz.md#turning-it-on-and-off).
- Sounds on the command line. `ddsonic --sound pink` starts with Pink noise selected and the other noise colors queued, as Enter on it in Sounds does, and plays it when auto-play is on, as files given on the command line are. A sound is named by its ID or its title, in any case; `ddsonic --sound list` shows them. `ddsonic remote sound rain` plays a sound in the running player through the v2 `track.play` operation. `--sound` is refused beside files, URLs or `--playlist`, and a name that is no sound's is refused before anything starts or is sent. Choosing a sound downloads nothing; an ambient recording downloads on its first play, as before.
- Control the sleep timer from the command line: `ddsonic sleep MINUTES` sets the running player's timer (whole minutes from 1 to 1440), `ddsonic sleep off` turns it off, and `ddsonic sleep status` prints the time left. `ddsonic --sleep MINUTES` starts the player with the timer set. All of them use the same timer as `Z`, with the same fade and pause, and nothing is saved. The control socket offers the matching `sleep` operation; its result adds an optional `sleep` object, which other operations never include. See [Sleep timer](docs/ddsonic/navigation.md#sleep-timer).
- Radio favorites added from the directory Catalog or search results also save the station's Radio Browser ID (`stationuuid`) in `radio_favorites.toml`. Stations favorited from the playlist, the playing station or the Library's station lists save no ID. Favorites are still matched by station URL, IPC favorite IDs stay `f:<station URL>`, and existing files are read unchanged. An older ddsonic drops the new line the next time it saves a favorite.
- `metadata_enrichment`, a root key of `config.toml`, off by default. While it is off, Track Info ends with a muted "Metadata enrichment disabled" and nothing is sent anywhere. With `metadata_enrichment = true` in `config.toml`, Track Info looks up the track playing now on MusicBrainz by sending its artist and title as a search: a local file's artist and title tags, or a station's "Artist - Title". A local file's album is used only on this machine, to pick out the release, and is not sent; ddsonic does not read MusicBrainz IDs from files. It shows the recording MusicBrainz identifies and, only when the release is verified, the release, beside the track's own tags; anything less certain shows nothing. A local track with no artwork of its own shows its verified release's front cover from the Cover Art Archive, which is sent only that verified release ID; the image is held in memory only. Requests go over HTTPS, at most one a second to each service, and name ddsonic and its project page. Spotify tracks are never sent. [docs/ddsonic/musicbrainz.md](docs/ddsonic/musicbrainz.md) lists what is sent.

### Changed
- **`config.toml` has a new layout, and the `[ddsonic]` table is no longer read** (#318). This is an intentional break: there is no alias and no automatic migration, and ddsonic does not edit your file. `border`, `artwork`, `netease_lyrics`, `metadata_enrichment`, `sleep_fade_seconds` and `sleep_timer_presets_minutes` are now root keys, at the top of the file; `spotify_refresh` is `refresh` under `[spotify]`, and `radio_directory_refresh` is `directory_refresh` under `[radio]`. A `[ddsonic]` table in any shape (a header in any case, dotted keys, an inline table, subtables) stays in the file untouched and has no effect, so its settings are at their defaults until you move them: the weekly radio directory check resumes if you had turned it off, artwork shows again if you had hidden it, NetEase lyrics and metadata enrichment stay off, and the border and sleep timer settings reset. `youtube_refresh` and `youtube_playlists` are no longer named at startup. Settings → Artwork in Track Info and Metadata Enrichment save the root keys, keeping the rest of the file, an old `[ddsonic]` table included. See [docs/ddsonic/files.md](docs/ddsonic/files.md#the-configtoml-layout) for the mapping.
- Spotify's startup sync now waits until the last sync is **6 hours** old (was 2 hours). `refresh` under `[spotify]` accepts `"2h"` or more; `"off"` (or `"0s"`, which used to sync at every start) syncs only when you press `r` or sign in, with no automatic retry and no background album fill until then. `directory_refresh` under `[radio]` keeps its weekly default, its one-day minimum and `"off"`.
- The sections of cliamp's providers that ddsonic does not offer (`[navidrome]`, `[lyrion]`, `[plex]`, `[jellyfin]`, `[emby]`, `[audiobookshelf]`, `[qobuz]`, `[tidal]`, `[yandex]`, `[podcast]`) are no longer read. ddsonic built none of them from the file before; they stay in the file untouched.
- On Linux, switching the audio output (the device picker, `ddsonic device NAME` and the control socket's `device` operation) now moves only ddsonic's own stream, matched by its process. When the sound server lists no ddsonic stream to move, the switch fails with "no ddsonic audio stream is open to move" and changes nothing: it no longer changes the system default output for every application, and the choice is not saved. A device that does not exist is refused by name. `audio_device` and `--audio-device` still choose the device at start.
- `Ctrl+G` now cycles the key-binding hint bar through three levels: Full (the bar as before), Minimal (each screen's essential keys, so the Library and queue bars take one or two rows instead of several) and Off. Off is still remembered in `hide_help_bar`, and a bar hidden that way comes back Full with one press; Minimal lasts for the session. `Ctrl+K` now also opens the keymap in the Library, Search Results and the queue, so the complete key reference is available whatever the bar shows.
- `S` now also sorts **Artists** in Local and Spotify, A–Z (the order Artists opens in) and Z–A, and Local's **Genres**: A–Z (the order Genres opens in), Z–A, Most Albums and Fewest Albums, by the album count each genre shows. Latin names come first in both directions; Genres now open A–Z the way the other lists do, so an accented genre ("Électro") files under its letter. The header names the order, and each new order shows from the top. The order lasts while the list is open, through a sync, and is not saved. An artist's or a genre's albums keep their order.
- `S` also sorts Spotify's saved **Albums** by **Recently Added** and **Oldest Added**, after the release orders, using the date Spotify gives for when you saved each album. Albums with no date come last in both directions, and albums saved at the same time are in title order. The added orders are offered once Spotify's ordinary sync has stored your saved albums under this version (an earlier version stood its sync time in for a missing date, which cannot be told apart), and not when no album has a date. Nothing extra is asked of Spotify. Local Music has no added orders.
- `S` now sorts **Albums** in Local and Spotify, as it sorts the radio lists: Album A–Z (the order Albums opens in), Album Z–A, Artist A–Z, Artist Z–A, Newest Release and Oldest Release. The header names the order, and each new order shows from the top. The release orders use the release year Spotify or your files' tags give, with albums of unknown year last; they are not offered when no album has a year. Latin names come first in both directions. The order lasts while the list is open and is not saved. `o`, which switched Albums between title and artist, is retired: use `S`. `s` still stops playback, and `S` still saves an album in Spotify's own search.
- Once the station directory has been downloaded, Radio → Browse Stations → **Countries** and **Genres & Tags** are read from the local copy and make no network request. They list every country under its region heading and every tag, each with the number of stations the copy holds, with no limit, and open and sort as before. A country's or a tag's stations are then all of its stations, A–Z or Z–A (`S`), loaded a page at a time as you scroll, with no "Limited to 200 stations" note. Before the first download they are read online as before. Your own country's regions are listed only online.
- Station Details and Track Info label a radio station's codec and bitrate **Reported codec** and **Reported bitrate**: they are what the directory reports, not what the stream was found to be.
- Radio directory lookups survive a busy or unreachable Radio Browser server. After a network error, timeout, HTTP 429 or server error, ddsonic finds the directory's other servers through DNS, or through its published server list when DNS names none, and tries up to two of them. Each request is limited to 10 seconds and the whole lookup to 30, which a genre with several spellings, or the Countries list with your regions, shares. A failing lookup can therefore take up to 30 seconds instead of 10. Within one genre with several spellings, a mirror that answered after the usual server failed is asked first for the remaining spellings.
- Leaving or reloading a Library radio list, starting a new radio search or leaving it, and cancelling an IPC job now stop the directory lookup behind it. In headless mode a country's or region's stations (`provider.tracks`, `provider.load`), a catalog page and a station search no longer hold up other controls, ticks or state requests while they wait for Radio Browser, and a later playlist load, queue change (adding, playing, removing, moving or clearing tracks, or loading a URL), stop, pause, next or previous stops a radio load that is still waiting, so it never replaces that queue or restarts playback. IPC station searches no longer clear the radio pane's own search results.

### Removed
- **All Music** is no longer on the Music root. It repeated each source's own Albums and Artists in one list, so the root now starts with your first source. Browse a source's albums and artists from its own entry, or find them across sources with Search (`/`), which shows each source in its own tab. Nothing you saved is affected: your catalog, config, playlists, history and resume state are unchanged, and ddsonic never stored anything for All Music.
- The hidden `mono`, `open`, `plugins`, `protocol`, `radio`, `qobuz`, `tidal`, `youtube` and `upgrade` commands, which only said they were not part of ddsonic. Their code was already gone. Each word is now read like any other word on the command line, as a file or folder to play, so `ddsonic radio` plays a folder named `radio`, and without one it reports that the path does not exist. YouTube addresses, `ddsonic search` and `search-sc` are still refused.
- `CLIAMP_CONFIG_DIR` no longer moves ddsonic's config directory. ddsonic reads only `DDSONIC_CONFIG_DIR`, then `$XDG_CONFIG_HOME/ddsonic`, then `~/.config/ddsonic`, so a `CLIAMP_CONFIG_DIR` exported for cliamp leaves ddsonic's config, sign-ins, control socket and playlists where they are. Nothing is copied or moved: if you pointed `CLIAMP_CONFIG_DIR` at ddsonic's files, set `DDSONIC_CONFIG_DIR` to that folder instead.
- `ddsonic eq --band N <dB>`, which set one EQ band of the running player, and `ddsonic visstream`, which printed the visualizer's bands as NDJSON. `ddsonic eq <preset>`, `--eq-preset`, `ddsonic vis`, the equalizer and the visualizers are unchanged, and so is the IPC interface, including the `eq` operation's band parameters and `spectrum.get`. `ddsonic eq` now refuses a blank preset name, which the player read as setting band 0 to 0 dB. `visstream` is now read like any other word on the command line, as a file or folder to play.

### Fixed
- Player settings in `config.toml` (`theme`, `volume`, `shuffle`, `provider` and the rest) are read only from the top of the file, before any section, as documented. A section ddsonic doesn't know or no longer reads (`[lastfm]`, `[ytmusic]`, `[ddmus]`, `[omatunes]`), a table under a section it reads (`[spotify.extra]`, `[ddsonic.sub]`), and an inline table (`misc = { theme = "Nord" }`) no longer override them, so a theme saved from the player is the theme the next start uses. Such sections are still left in the file as written.
- Quitting no longer saves the theme. A theme is saved when you choose it, in the theme picker or with `ddsonic theme NAME`. Before, quitting wrote the theme that was showing over the `theme` line in `config.toml`: a `--start-theme` override, the value of `theme = "$NAME"`, or terminal colors in place of a configured custom theme whose file could not be found. Quitting with `theme` held as a table no longer reports a refused save, because nothing is saved.
- `ddsonic theme "Default - Terminal colors"` sets terminal colors, as `ddsonic theme default` does; the name is the one the theme list shows. A chosen theme is saved under its own name (`ddsonic theme NORD` saves `nord`), and terminal colors are saved as `theme = ""`. A theme name that is not found leaves the theme showing as it was, where before it could switch to another theme after custom theme files changed. `--start-theme "Default - Terminal colors"` also works, and a configured theme that is not found is noted in the log.
- Saves to `config.toml` that happen at the same time no longer lose one another's change. Each save read the file, changed its line and replaced the file, so a second save that started before the first one finished (a second ddsonic quitting with its theme, `ddsonic setup`, or two settings saved together) wrote the file without the first save's change. Every save from the player and from `ddsonic setup` now waits for the other to finish, then starts from what it wrote. They take turns through an empty `config.toml.lock` beside `config.toml`, readable only by you. Windows has no such lock yet, as for the radio favorites.
- Ogg FLAC radio stations are played from the response ddsonic opened instead of a second connection, and Station Details shows the stream's own codec (Ogg FLAC), sample rate, channels and bit depth from the FLAC header in that stream, rather than nothing. A chained stream's next song updates them, and they are dropped when the stream can't be followed. Ogg Vorbis and other stations are unchanged. Ogg FLAC still needs ffmpeg.
- Library search (`/`) keeps its results while you start the next word of a name. Typing `ozzy o` no longer drops Ozzy Osbourne between `ozzy` and `ozzy os`, in every tab: Spotify, Local, Radio's favorite channels and Sounds. A single letter on its own still matches only a whole word.
- With `provider = "radio"` or `--provider radio`, ddsonic no longer downloads pages of the Radio Browser directory in the background at start and whenever a track starts. The pages came from the inherited cliamp radio pane, which ddsonic's Library never shows, and could not be cancelled. The live channels are still queued at start, and remote control's `provider.catalog` still pages the directory on request. Its `c:N` rows now come only from those requests and no longer depend on how many background pages arrived first.
- Switching radio stations could show a song from the previous station as the new one's now-playing title. The previous station keeps playing while the next one connects, and a title it sent then, or one its NTS or FIP now-playing lookup returned, was shown for the new station until that station sent its own, or for as long as it played if it sends none. A station's titles are now shown only while it plays. If the new station fails to start, the station still playing keeps its title, and preparing the next queued track no longer clears the title of the station playing.

## [1.2.0]

ddsonic 1.2.0 adds Sounds, Duck Pond and Spotify album saving, makes Spotify and general playback more reliable, and retires YouTube, yt-dlp and other sources and inherited code that ddsonic no longer supports. Your config, catalog, playlists and saved files are kept. Read the notes on `config.toml` under Changed before upgrading if your config has double-quoted values with backslashes.

### Added
- **Sounds**, a new entry on the Music root beside Radio. **Generated Noise** plays white, pink, brown or gray noise, generated by ddsonic, until you stop it. All four colors play at the same conservative loudness in a 20 Hz to 20 kHz band, and gray noise follows the ISO 226 equal-loudness contour at 60 phon. **Ambient Sounds** offers fourteen looping recordings, twelve from Blanket and two spaceship recordings by Tim Verberne. Each recording is downloaded from ddsonic's GitHub releases the first time it plays, checked against the size and SHA-256 built into ddsonic, and kept in the cache folder, so later plays need no network. Sounds use the same keys, volume, EQ, visualizer and sleep timer as music, and one thing plays at a time. Noise is not resumed at the next start.
- Save an album to your Spotify library from Spotify's own search by selecting it and pressing `S`. ddsonic sends Spotify's Save Items to Library request once, with the `user-library-modify` permission its sign-in has requested since 1.0, so it asks for nothing new. The save carries on if you leave the results or search again, and its outcome is shown on the status line. It downloads no audio, adds nothing to a playlist and never removes albums. The album appears in **Spotify > Albums** after the next sync.
- Favorite cliamp radio channels. Press `f` on a channel that has songs to add it to Radio's Favorites, where channels and stations share one A–Z list and Enter on a channel queues its songs. Library search finds favorite channels by name. A favorite is only ever removed by you.
- **Duck Pond**, a visualizer with a mallard drake floating on a blue pond. The waves follow the music, with slow swells from the low end, quicker ripples from the middle and glints from the highs, and the water settles flat in silence or when paused. The duck is drawn to fit the panel, so the default seven rows show a whole bird. Choose it with `v` or the visualizer picker, or set `visualizer = "Duck Pond"`. Terminals without 24-bit color show the nearest colors they have.
- Local music now includes AIFF and AIFF-C files (`.aif`, `.aiff`, `.aifc`). They play through the optional `ffmpeg`, and without it they are listed with a note that `ffmpeg` is required. Title, artist, album and genre come from the file's ID3 chunk as written by iTunes and macOS, and otherwise the file name is used.
- `sleep_timer_presets_minutes` in the `[ddsonic]` table sets the times that `Z` steps through, as whole minutes from 1 to 1440 in increasing order, for example `[1, 2, 5]`. Any other value keeps the default 15, 30, 45, 60 and 90 minutes.

### Changed
- The library menus are curated. **Spotify** opens on **Favorites**, your Liked Songs under a new name, then Playlists, Albums and Artists. **Local** lists Playlists, Albums, Artists, Genres, then Folders. **Radio** lists Favorites, Recently Played, Discover, then Browse Stations. **Discover** lists Trending Stations, Popular Stations, Genres & Moods, Lossless, High Quality, then Surprise Me. **Browse Stations** lists All Stations, Countries, Genres & Tags, then **CLIAMP Radio**, the cliamp radio channels, retitled; a channel in Favorites or Recently Played is still marked `cliamp radio`. The lists themselves, their orders and their keys are unchanged.
- Library search (`/`) shows one source at a time in tabs for Local, Spotify and your other music sources, Radio and Sounds. You type one query and each tab ranks its own results. `Shift+←` and `Shift+→` switch tabs from the query or the results, and a `source:` query such as `source:sounds` shows that source's tab. A tab with no matches is dimmed rather than hidden, and each tab keeps its cursor. With a single source set up, search has no tabs.
- Enter on an album in Spotify's own search now opens its track list instead of replacing the queue. Enter on a track plays the album from that track, and `Esc` returns to the results. A local album you open fills in missing track durations with `ffprobe` when it is installed.
- Radio lists **Browse Stations** before **Favorites**. In the radio directory, Genres & Tags groups tags that differ only in spacing or hidden characters, such as "smooth jazz" and "smooth  jazz", and a grouped tag lists stations from every spelling, up to the usual 200.
- Local genres that differ only in letter case or surrounding spaces, such as "Rock" and "rock ", are now one genre. Your files and stored tags are unchanged.
- `config.toml` is now read and written as TOML. Comments after a section header or a value, arrays and strings over several lines, and dotted or quoted keys mean what TOML says, and a list setting written as an array keeps each entry exactly as written. Saving a setting from the player or `ddsonic setup` changes only that setting's lines and keeps your comments and other keys. A setting written as a dotted key is updated where it is. A section written as an inline table is not saved into, and the file is left unchanged with a message saying how to move its entries. A setting that the file holds as a table, such as a `[theme]` section or `theme = { ... }`, is not replaced either: the file is left unchanged, quitting says so and continues, and `ddsonic setup` shows why. A save that would make a readable file invalid leaves it unchanged.
- In double-quoted `config.toml` values a backslash now starts a TOML escape. A value written with doubled backslashes, such as `"C:\\Music"`, now has one backslash where it had two, and a lone backslash that starts no escape makes the file invalid, so ddsonic reports it and does not start. Check double-quoted paths and passwords that contain backslashes, or put them in single quotes. At startup, ddsonic leaves a file it cannot read unchanged.
- When the Spotify sign-in address is shown for opening by hand, the screen now says to click or Ctrl+click the link rather than select its rows, since a selected address can pick up line breaks that Spotify then refuses.
- The key lists show `e` (cycle EQ preset) only where pressing it does that.
- `THIRD_PARTY_NOTICES` now reproduces the MIT license of `github.com/xlab/vorbis-go`, the Go bindings to the Vorbis decoder that Spotify playback uses. That license covers only the bindings, and Xiph.Org's libvorbis and libogg keep their own BSD-3-Clause licenses.
- Maintenance. The terminal interface now uses Bubble Tea 2.1.3. With the retirements below, ddsonic drops a large amount of inherited code and several dependencies, which makes it smaller and easier to maintain.

### Removed
- YouTube and YouTube Music, so that ddsonic can focus on fewer, well-supported sources. Their library entry, sync, search (including `ddsonic search`), sign-ins, setup step, `--provider ytmusic`, `--expand-playlist` and playback of YouTube addresses are gone, along with the dependencies only YouTube used. `ddsonic youtube` now only says YouTube was retired. A YouTube address from the command line, the control socket, a playlist file or the restored queue is refused with "YouTube and YouTube Music were retired from ddsonic", and nothing else plays in its place, also when `provider = "ytmusic"` is left in `config.toml`. YouTube settings are ignored and named once at startup. The catalog keeps what YouTube Music synced without showing it, and your playlists and saved audio are left as they are.
- yt-dlp and the web pages it played, which were SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase Cloud Music pages, `scsearch:` searches and `ddsonic search-sc`. Such an address is refused with "SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase pages were retired from ddsonic" wherever it comes from, and nothing is fetched or played in its place. Direct audio and stream addresses, HLS streams, M3U and PLS playlists, internet radio, the cliamp radio channels, Spotify, local files and FFmpeg are unchanged. Playlists keep these addresses, saved audio stays in your downloads folder, and ddsonic neither runs nor removes a yt-dlp you installed.
- Track Save. `Ctrl+S` no longer copies the current track into a downloads folder and now does nothing, and the control socket no longer offers `save`, so `ddsonic remote call save` says Track Save was retired. Tracks you saved earlier stay where they are and play like any local file. A `[downloads]` section in `config.toml` is read past and never edited. Saving an album to your Spotify library with `S` is unaffected.
- Inherited code that no ddsonic release used. This is the Lua plugin system with its `gopher-lua` dependency, the code behind the already refused `open`, `protocol`, `radio` and `mono` commands and the `--mono` flag, cliamp's self-upgrade code, and cliamp's SoundCloud, Mixcloud and NetEase providers. Those commands and `ddsonic plugins` still say they are not part of ddsonic, `ddsonic upgrade` still points to the releases page, `mono = true` in `config.toml` still turns mono on, and plugin files and `[plugins]` sections are left untouched.

### Fixed
- Pausing, resuming, skipping and stopping no longer replay a moment of old audio, which 1.1.0 listed as a stutter on resume and a fragment of the previous track after a switch. A track started or a seek made while paused now starts cleanly, and a plain resume continues where it paused. macOS has a remaining case, described under Known limitations.
- At a playback speed other than 1.0x, a skip, a seek or a stop followed by another track no longer starts with a moment of the previous audio. Speed controls are unchanged from 1.1.0, with `[` and `]` stepping by 0.25x between 0.25x and 2.0x while keeping the pitch.
- A local track started while a stream was still connecting no longer stays under "Buffering…" with Enter ignored and no advance at its end.
- Skipping a Spotify track while it is still opening no longer makes ddsonic avoid healthy Spotify audio servers for up to 15 minutes. A server that really fails, or stalls an opening until it times out, is still avoided.
- Ending a Spotify track by a skip, a stop or its end now closes its download and waits for its pending chunk downloads to stop. A Spotify track that cannot be played releases its decoder at once instead of at exit, and one that fails after its download began reports its own error at once instead of waiting for a timeout.
- Spotify tracks in Ogg Vorbis no longer lose their last moment, up to about 200 ms at 160 kbps. ddsonic now also closes Spotify Vorbis decoders when they are no longer needed, which 1.1.0 listed as a known limitation. Its effect on the memory use of long sessions has not been measured.
- When Spotify keeps refusing a track's audio key after a silent reconnect, ddsonic now shows `Couldn't start <track>. Please try again shortly.` and keeps the sign-in, instead of asking you to sign in again. Sign-in is still asked for when Spotify no longer accepts the stored credential.
- Spotify albums opened from Spotify's search, or from the live library used when the catalog cannot be opened, now give their tracks the album's cover in track info, notifications, MPRIS and remote commands.
- Spotify's background album filling asks Spotify only once a session for an album Spotify refused, instead of again after every sync. A cancelled Spotify library sync now stops at once instead of waiting up to 30 seconds for the session setup.
- A large local library no longer crowds Spotify and radio matches out of library search.
- Some radio stations, such as 102.5 KZDK and Q104.3, showed raw `key=value` metadata as the now-playing title. ddsonic now shows the title, after the artist when the station sends one.
- A playlist file that starts with a UTF-8 byte order mark no longer loses its first entry, which the next change to the playlist then removed from the file.
- Tracks found to have no artwork are remembered in a bounded list instead of one that grew for the whole session.

### Security
- Release builds for Linux amd64 and macOS arm64 link mpg123 1.33.7 instead of 1.32.6. It includes the fix for CVE-2024-10573 and later decoder and seek fixes in libmpg123, which decodes Spotify tracks played in MP3 format.
- ddsonic builds with `golang.org/x/net` v0.62.0 instead of v0.60.0, which fixes GO-2026-6860 and GO-2026-6866 in its HTML package. ddsonic uses that package only to decode the character set of podcast feeds. Related `golang.org/x` modules move to the versions it needs.
- New log files are created readable only by you. Existing log files keep their permissions.
- Radio directory and now-playing responses are limited in size, lyrics are stripped of control characters before they are drawn, and embedded album art over 10 MiB, which was never displayed, is no longer written to the artwork cache.

### Known limitations
- On macOS, starting another track, stopping and then playing, or seeking while paused can still begin with a moment of old audio, up to about half of `buffer_ms`, followed by a short silence. A lower `buffer_ms` should shorten it, and resuming before changing tracks avoids it. Linux checks of the same cases were clean.
- The memory use of long Spotify sessions has still not been measured by format, for Ogg Vorbis or MP3, and the growth recorded for 1.1.0 is not explained. If ddsonic's memory keeps growing in a long session, quit and restart it.
- Ambient Sounds needs a network connection the first time each recording plays.
- The other Spotify limitations listed under 1.0.0 and 1.1.0 still apply, except where these notes change them.

## [1.1.0] - 2026-11-19

### Added
- A sleep timer. `Z` (Shift+Z), in the library and the queue, steps through 15, 30, 45, 60 and 90 minutes, then off; each choice counts from the moment it is made. The header shows the time left. When the time is up, playback pauses, keeping the track, its position and the queue, and `Space` resumes. Before that the music fades out, reaching silence when it pauses, without changing your volume setting. The fade lasts 30 seconds by default; `[ddsonic] sleep_fade_seconds` sets it (0 to 3600, and 0 pauses without a fade). During the fade, a volume or playback command, from a key, the media keys or `ddsonic` commands, brings the sound back and turns the timer off. The timer is not kept across a restart.
- In the library's Queue view, `X` clears the whole queue and Up next, stopping playback; a loaded saved playlist is left as it was. `Ctrl+Z` brings the cleared queue back (its tracks, order, position, shuffle, repeat, Up next and playlist name) without restarting playback, until the queue next changes.
- Radio lists sort A–Z by the name they show: Favorites, the cliamp radio channels, a country's or a tag's stations, and the results of "Search the radio directory". A country's or a tag's stations and a directory search are still the directory's 200 most-voted, and say so above their rows ("Top 200 by votes, listed A–Z."). Genres & Tags still lists the most-used tags first, countries stay grouped by region, the live channels queued at startup keep cliamp radio's order, and the library search's Stations section keeps its ranking.

### Changed
- Local > Folders (and `o`) lists folders and playable audio files, and leaves out other files such as covers, logs and cue sheets; the header says how many it left out. `f` shows all files, and back, for the session. Dotfiles stay hidden either way.
- Library rows keep their columns: on every row of a list, a row's detail and a track's number, source and duration each start at the same place. Rows are as wide as their text needs, up to 160 columns or the window, and text is shortened only when the row has no room left. A title or detail that does not fit is cut after a whole word, with "…"; a single word wider than its column, or text without spaces, is cut within it. The queue and Up next are unchanged.
- The NetEase lyrics fallback is off by default, because it sends the artist and title over unencrypted HTTP. `[ddsonic] netease_lyrics = true` turns it back on. Lyrics that only NetEase has now show "No lyrics found" unless it is on. See [docs/ddsonic/lyrics.md](docs/ddsonic/lyrics.md).
- When the Spotify sign-in could not be renewed for the moment (network or Spotify trouble), the message no longer advises `ddsonic spotify reset`, which deletes the stored sign-in; it says the sign-in is kept and ddsonic tries again later. When Spotify cannot be reached, the error says Spotify is unavailable for now and the sign-in is kept, rather than "sign-in unavailable".
- `ddsonic upgrade` points to the releases page and to building from source, and no longer mentions a package manager or the AUR, where no ddsonic package exists yet.
- With a reachable stable tag, `make build` reports the highest such tag, followed by `-<commits since>-g<commit>` on later commits (it was counted from `v1.0.0-rc.3`). Release builds are unchanged.

### Removed
- The offer to install yt-dlp at startup. When yt-dlp is missing, ddsonic now prints how to install it and starts with YouTube off. It never runs a package manager, `sudo` or `pip`, and never waits for input for this.

### Fixed
- A busy or unreachable lyrics service (a network error, a timeout, or a 429 or 5xx answer from LRCLIB) showed "No lyrics found". When no other source has the lyrics, it now shows "Lyrics service unavailable, try again later."
- The undo of `x` and of Up next's `d` and `c` could bring back an old queue after another list had been played. The queue's undo now holds only until the queue next changes; `Ctrl+Z` then says "Nothing to undo".
- The Linux third-party notices omitted the notice of mpg123's `icy2utf8.c`. Release builds now include it, and the release script refuses notices without it. The published v1.0.0 files are unchanged.
- When `~/Music` did not exist yet and no music folder was set, Local's index failed at every start: the header read "sync failed · cached" and Local's lists stayed on "Indexing your music…". Local is now simply empty ("No music found in …"), and ddsonic does not create the folder. Everything else behaves as before: a folder you set, a default folder that holds an indexed library (an unmounted drive keeps its index), and an unreadable folder ([#82](https://github.com/DaphnisDuck/ddsonic/issues/82)).
- ddsonic kept sending Spotify Web API requests after Spotify had asked it to wait. Every "too many requests" answer (HTTP 429) now stops them for as long as Spotify's `Retry-After` asks, or 60 seconds when it gives no usable wait; a later answer never shortens the wait. Nothing is retried inline: a request fails at once with "rate limited until" and the time. The wait is kept in `library.db`, so a restart does not ask Spotify again early. See [docs/ddsonic/catalog.md](docs/ddsonic/catalog.md) ([#171](https://github.com/DaphnisDuck/ddsonic/pull/171)).
- A spent Spotify quota (`QUOTA_EXCEEDED`) was not recognized. ddsonic now says "quota exceeded (no reset time given)" and pauses automatic sync, retries and background album filling, including at the next start, until a sync you start with `r` (or by signing in) succeeds ([#171](https://github.com/DaphnisDuck/ddsonic/pull/171)).
- Quitting could lose a Spotify wait or quota pause that a request had just brought back, so the next start could send automatic requests. On a normal quit, ddsonic now refuses new Spotify Web API requests at admission (a send admitted just before may still go out, and is waited for), waits up to 5 seconds for the requests already in progress, and tries, within time limits, to record what they bring back before closing the catalog ([#177](https://github.com/DaphnisDuck/ddsonic/pull/177)).
- YouTube Music background work kept going after YouTube answered with a rate limit, a bot check or a spent Data API quota. Automatic sync and track-detail reading now stop at the first such answer and stay stopped, including across restarts, until a sync you start succeeds. Browsing, search and playback are not held ([#176](https://github.com/DaphnisDuck/ddsonic/pull/176), [#170](https://github.com/DaphnisDuck/ddsonic/issues/170)).

### Known limitations
- The Spotify limitations listed under 1.0.0 still apply, and the Vorbis one is wider than 1.0.0 states.
- Spotify playback in Ogg Vorbis: every Vorbis decoder ddsonic opens keeps its memory until you quit, whether or not its track was played, because ddsonic does not close Vorbis decoders (closing one can abort the program with the Spotify library ddsonic uses). About 141 KiB per open was seen in one measurement, with a test file and that computer's libvorbis; that is not an established cost for every system, and the release build was not measured. This is the limitation accepted for 1.0.0, not a new one in 1.1.0.
- The memory use of long Spotify sessions was not measured by format for this release, for either Ogg Vorbis or MP3. ddsonic can log which format each Spotify stream opened in, but the required format-attributed memory measurements were not completed. In one recorded run on Linux, on a pre-release build and with the format unknown, ddsonic's anonymous resident memory rose from 41,684 to 100,204 KiB, an increase of 58,520 KiB, approximately 57.1 MiB, over about thirty attempted track starts, including failed starts. Those samples were not stabilized, the run was stopped incomplete, and it does not establish a decoder leak. Whether such growth continues, levels off or depends on the format is not known. If ddsonic's memory keeps growing in a long session, quit and restart it. The measurements remain planned for a later release.
- A brief stutter on pause and resume, and a fragment of the previous track after switching tracks by hand, can still be heard. Both have been seen on Linux and macOS; the cause is not yet known.
- Spotify and YouTube Music waits and pauses: a request already sent cannot be called back. A pause can outlast the sync that ended it: after a restart, automatic work can stay paused until another sync you start succeeds (it never sends more). Spotify's token refresh, its internal client API (spclient), playback and artwork are outside the Spotify wait. Separate ddsonic processes or profiles each keep their own. Recognizing a YouTube limit depends on yt-dlp's error wording, and yt-dlp's own internal retries are unverified. A wait or pause seen while quitting can still be lost if the 5-second wait or a write's own time limit runs out before it is recorded, or if ddsonic is killed or crashes, and closing the terminal window is not guaranteed to quit normally.
- On a fresh profile, Spotify's background album filling fetches every saved album's tracks, one album every 10 seconds, so a large library can take hours across sessions. v1.0.0 paces it the same way; bounding it is tracked in [#178](https://github.com/DaphnisDuck/ddsonic/issues/178).
- Three Spotify recovery paths were verified only against test fakes, not against the real Spotify service: recovery after a refused stream, a long track continuing across a sign-in, and the teardown of a replaced session.
- Without a network, the cliamp radio error shown at startup can hide the short sleep-timer confirmation; the countdown in the header stays visible. This is v1.0.0's behavior.

## [1.0.0] - 2026-10-31

The first release for people who don't build from source. 1.0 adds no features to 0.10: it settles the command line, removes what ddsonic doesn't support, and ships a tested Linux build.

### Added
- A release build for Linux x86-64 with checksums, third-party notices, an SBOM and the complete corresponding source. It has no build attestation: `v1.0.0` was built locally in the pinned build image, not by the release workflow ([SECURITY.md](SECURITY.md#official-builds)). An AUR package, `ddsonic-bin`, is planned; it is not in the AUR yet.
- `ddsonic setup` sets up Spotify, YouTube Music and the Local music folder, and keeps every other line of an existing `config.toml`.
- `--version` answers in every build.
- The release archive holds `RELEASE-MANIFEST.json`: the version, the exact source commit and the binary's SHA-256, for a machine to read. A release build's `ddsonic --version` names that commit too (`ddsonic version v1.0.0 (commit …)`); a build from source prints the version alone, as before.
- A logo and an icon for ddsonic: a duck at a terminal. The release archive (in `share/`) and `make install` carry a launcher entry, `ddsonic.desktop`, and the icon in eight sizes from 16 to 512 pixels, so ddsonic appears in application menus and opens in a terminal; the planned AUR package, which is not published yet, is prepared to carry them too. The artwork is raster (PNG); its masters and layered sources are in `assets/branding`.
- The release archive carries the logo and the screenshot the README shows, beside it, so its copy of the README displays them; the planned AUR package, which is not published yet, is prepared to do the same.
- Desktop media controls can show ddsonic's icon: ddsonic names its launcher entry to them (the MPRIS `DesktopEntry`).

### Changed
- Renamed from ddmus to ddsonic. The executable, the config, data, cache and download folders, the config section (`[ddsonic]`), the `DDSONIC_CONFIG_DIR` variable, the log and socket, the media-key name (`org.mpris.MediaPlayer2.ddsonic`), the release files, the AUR package (`ddsonic-bin`) and the GitHub repository all changed. The candidate `v1.0.0-rc.1` was published as ddmus and stays that way. ddsonic does not read or move ddmus's folders: settings, sign-ins and the library are moved by hand, once; see [Moving from ddmus](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/files.md#moving-from-ddmus-100-rc1-and-earlier).
- The header reads `🦆 ddsonic` and the version, in place of "DaphnisDuck's Music Player", and desktop media widgets (the MPRIS identity) show `ddsonic`.
- The terminal's title reads `ddsonic` from the start, then the playing track as before. cliamp's intro line no longer scrolls through it at startup.
- `--provider`'s help calls `cliamp` the legacy provider key for Internet Radio. The key itself is unchanged.
- `ddsonic --help` opens with "music for your terminal", the logo's tagline, in place of cliamp's "retro terminal music player".
- The README says how the ddsonic name, logo and icon may be used: the code's licenses don't cover them, the artwork may be redistributed with ddsonic and its packages (resized or converted as packaging needs), and neither may identify a modified or unrelated project.
- ddsonic 1.0 supports Spotify, YouTube Music, local files and internet radio. cliamp's other providers (Navidrome, Plex, Jellyfin, SoundCloud and the rest) are not offered: `--provider` and `setup` no longer list them, and their sections in `config.toml` are left untouched but have no effect.
- The log and the IPC socket are named `ddsonic.log` and `ddsonic.sock` (they kept cliamp's names before, and were `ddmus.log` and `ddmus.sock` in 1.0.0-rc.1). A script that opens the socket by path needs the new name.
- In "Search Spotify for …" and its YouTube Music twin, Enter replaces the queue, as playing from the library does. The YouTube Music twin exists only when YouTube Music signs in with browser cookies alone; with an OAuth client configured, YouTube Music has no live search.
- YouTube Music's "Albums" and "Artists" lists are now "Albums from tracks" and "Artists from tracks", and each says above its rows, when space permits, what it holds: the albums and artists found in your Liked Music and synced playlists (albums may be incomplete). Saved YouTube Music Library Albums and followed artists are not synchronized, and never were; the old names read as if they were. In All Music and search, these rows are labelled `YouTube · from tracks`. Nothing about what syncs has changed.
- By default, Spotify syncs at startup when its last successful sync is more than two hours old (it was 30 minutes).
- A `config.toml` that is not valid TOML now stops ddsonic from starting, with the file, the line and column and the parser's message, and the file left as it was. Before, ddsonic skipped what it could not read and started on defaults for it, without a word. A missing config file still means the defaults, and a valid file is read as before; unknown keys and sections are still ignored. Values that are not TOML are now errors too, such as a string without quotes (`theme = Tokyo Night`) or a key given twice. One line is still accepted as older versions wrote it: `audio_device = <name>` without quotes, which choosing an output device used to save; ddsonic now writes it in quotes. See [ddsonic files and names](docs/ddsonic/files.md).
- ddsonic names itself, not cliamp, in the HTTP requests it makes (radio streams, the station directory, lyrics): `ddsonic/<version>`.
- `shuffle` and `repeat` reject values they don't know.
- `ddsonic upgrade`, which has never updated ddsonic, now points to the package manager and the releases page.
- The executable is distributed under GPL-3.0, because it links go-librespot; ddsonic's own source stays MIT.

### Removed
- Lua plugins: none is loaded, and the `plugins` command and its IPC operations are gone. Plugin files and `[plugins.*]` config stay where they are, unused.
- `--daemon` (headless mode), `--mono`, `--expanded`, `--simplified`, and the `mono`, `open`, `protocol`, `qobuz`, `radio` and `tidal` commands. `cliamp://` links are neither registered nor handled; see [docs/ddsonic/files.md](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/files.md#still-shared) if an earlier version (as ddmus or omatunes) registered them.
- The Logo visualizer, which draws cliamp's name. A config that names it starts with the default visualizer.
- cliamp's Nix flake, desktop entry, icons, website and install script, which built or installed cliamp. ddsonic installs from the release archive or source (an AUR package is planned but not available yet), and has a launcher entry and an icon of its own.

### Known limitations
- Spotify sign-in: if ddsonic quits, or the work is cancelled, in the moment between Spotify issuing a new refresh token and ddsonic accepting it, the stored sign-in is left as it was, and the next start may ask you to sign in again. The stored sign-in is never left half-written.
- Spotify sign-in: the session a sign-in replaces is retired at once, but its network connection is closed by the Spotify library, which can take a while when that library is reconnecting during a network fault. Until then the old connection stays in memory, and several can pile up if you sign in repeatedly during such a fault. They go when the library finishes, or when you quit.
- A Spotify track that was being opened at the moment its session was replaced by a sign-in fails; play it again. A track already playing keeps playing.
- Spotify playback in Ogg Vorbis: when a track's stream has arrived but the track is never played, because opening it was cancelled or overtaken or a sign-in replaced its session at that moment, the memory of that stream's decoder may not be given back until you quit. The Spotify library ddsonic uses cannot yet release such a decoder safely. Nothing is played wrongly and the stored sign-in is not affected.

### Fixed
- A Spotify sign-in could be marked as refused, or its stored credential overwritten by an older one, when two renewals of the Spotify token overlapped. One part of ddsonic now holds the token and the stored sign-in, renews it one request at a time, and takes an answer only for the token it is about.
- A Spotify request that met a rate limit could renew its token a second time when the wait was over. It renews once.
- The sync a Spotify sign-in asks for could be dropped when an older sync was still finishing, leaving the library empty until the next retry; so could `r` pressed in the instant after a sync ended. Both now run as soon as the older sync has finished.
- A Spotify sign-in that had already been cancelled could still show its address or open the browser.
- Asking to sign in to Spotify while ddsonic was still starting Spotify from the stored sign-in could renew the stored sign-in twice at once. The sign-in now waits for that start, and opens no browser when it worked.
- Opening a Spotify track, or replacing or closing a Spotify session, could wait on the Spotify library for as long as it was reconnecting, with the library's screens waiting behind it. Neither waits on it now.
- Spotify could not be signed in to from a home that had never signed in. Spotify's lists have been read from the catalog since 0.2, and from then on nothing on screen asked for the sign-in: the heading read "sync failed · cached" and every list "Syncing your library…", for good. The same dead end followed `ddsonic spotify reset`, and a sign-in Spotify revoked while ddsonic ran could not be renewed without a restart. Now the heading reads `Spotify sign-in required`, Spotify's menu starts with **Sign in to Spotify**, an empty Spotify list says "Sign-in required. Press Enter to sign in.", and signing in syncs your library at once. Spotify's own search and the playlist picker ask for the sign-in the same way; an add to a playlist is never repeated for you. A sign-in Spotify refuses no longer deletes the stored credential: it stays until a sign-in that worked replaces it. A change you asked for stays with the sign-in that stood when you asked: if you sign in again before it starts, or part-way through adding several tracks or creating a playlist and adding to it, what was done stays, the rest is not sent, and nothing is repeated or undone for you. The message says what is known: a track "was not added" when its request was never sent or was refused, and "may or may not have been added" when the request timed out or lost its connection. If the browser does not open, the screen shows the sign-in address as a link; that fallback is best-effort (a terminal or multiplexer without link support may have no usable way to take the address by hand, and below 80×20 not all of its text is shown).
- An empty Spotify list said "Syncing your library…" whatever had happened. It now says whether it needs a sign-in, is syncing, could not sync ("Couldn't sync Spotify. Press r to retry."), or is simply empty, and the heading says `· cached` only when there is a cache to browse.
- A Spotify track that would not play because Spotify could not be reached during the reconnect was reported as "sign-in required". It is reported as the outage it is; so is Spotify's own search when the sign-in's token could not be refreshed at startup.
- Stop and skipping did not end a YouTube Music track that was still loading. Its yt-dlp ran on unseen until it produced audio or 30 seconds had passed, so holding the skip key piled up one yt-dlp per track skipped. Stop, the next track, and a dropped or replaced preload of the following track now end the yt-dlp of the track they make unwanted at once, together with its duration lookup; Stop and a newer seek do the same for a seek that is still loading its new position. A seek that was overtaken by a change of track could also leave the new track playing in silence; it no longer touches a track that is not the one it was made in. Other yt-dlp work (a sync, a list being read, a track being saved) is not touched.
- Stopping yt-dlp could leave a copy of your browser's cookies in the temporary folder. To sign in with `cookies_from`, yt-dlp copies the browser's cookie database into a `yt_dlp…` folder under `/tmp` while it reads it, and removes the copy afterwards. ddsonic stopped yt-dlp by killing it (skipping a track that had just started, Stop, quitting during a sync, a timeout), and a yt-dlp killed at that moment cannot remove its copy. ddsonic now interrupts yt-dlp first, so that it cleans up, and gives every yt-dlp run a temporary folder of its own, which ddsonic removes when the run is over however it ended; without that folder yt-dlp is not run, and a folder that cannot be removed is reported. Quitting now stops every yt-dlp still running and waits a few seconds for it, so a track that was still being saved when you quit is not saved; save it again (a partial file may or may not be left and reused, which is up to yt-dlp and the source). Not covered: ddsonic itself being killed while yt-dlp runs. Folders left by earlier versions are not touched: look for `yt_dlp*` in your temporary folder and delete them yourself.
- yt-dlp's own configuration files could change what ddsonic did. yt-dlp reads options from a `yt-dlp.conf` beside its executable or in the folder ddsonic was started from, and from your user and system yt-dlp configuration; ddsonic did nothing to stop that. A configuration with `--mark-watched` made every signed-in read, a library sync included, add to your YouTube watch history, and other options could change the format, the output file or the account used. ddsonic now runs yt-dlp with `--ignore-config` and `--no-mark-watched`, for syncing, playing and saving alike. If you relied on a yt-dlp configuration file to change how ddsonic plays (cookies, extractor arguments, a proxy), it no longer applies: sign in with `cookies_from` and set a proxy through the environment; see [docs/ddsonic/youtube.md](https://github.com/DaphnisDuck/ddsonic/blob/main/docs/ddsonic/youtube.md#yt-dlps-own-configuration-is-not-read).
- Radio: `f` stars and unstars the highlighted station again. Nothing in the library could add a station to Radio → Favorites or take one out. It works in a country's or a tag's list, the radio directory's search results, Favorites, search results and the queue, on the selected station whether or not it is playing; the key bar shows it there. Favorites and search follow the change at once.
- Search results: a track and a radio station now say which source they are from (`Local`, `Spotify`, `YouTube`, `Radio`), as albums, artists and playlists did. The same recording held in two sources was two rows nothing told apart.
- Two quick volume changes from a desktop media control could freeze ddsonic; a dropped session bus could crash it.
- A stalled YouTube Music download froze every control until yt-dlp gave up.
- Opening a Spotify track on a stalled network froze ddsonic for up to 30 seconds.
- A Local playlist that lists a track more than once lost a copy on every save.
- A YouTube Music sign-in made inside ddsonic stopped working about an hour later, until a restart.
- A stalled Spotify request could hold a library sync until quit.
- A Spotify connection that stalled while starting up held every Spotify action behind it: a track stayed on "Buffering" and the sync never finished. Setting up the session now gives up after 30 seconds, and the next action tries again.
- Stop now cancels an album that is still opening from search.
- "Search Spotify for …" and its YouTube Music twin (present only when YouTube Music signs in with browser cookies alone) now say whose results they show and for what ("Searching Spotify for …", "Spotify results for …"). The screen read "Search" and "Results", so its rows could be taken for the library's own.
- Editing the query of such a search while it was still running left it on "Searching..." with Enter doing nothing, until Esc. Editing a live provider search now cancels the pending request, clears the loading state and allows a new search to start.
- A sync requested while another ran could run twice, and a sync that had just finished could cancel the retry of a newer one that failed, leaving that source unsynced until the next refresh.
- With a long config directory (a `DDSONIC_CONFIG_DIR`, `XDG_CONFIG_HOME` or `HOME` that puts the IPC socket's path over 107 bytes on Linux, 103 on macOS), ddsonic started normally but without its socket, so `ddsonic pause`, `ddsonic status` and the rest failed with "connect: invalid argument", and the only notice appeared after quitting. ddsonic now refuses to start with such a path and says which path is too long and by how many bytes; the commands print the same message. See [ddsonic files and names](docs/ddsonic/files.md).
- Hardening from an independent review of playback, catalog identity and sync.

## [0.10.0] - 2026-09-30

Released as ddmus.

### Added
- Album artwork in the track info view (`i` in the queue), in Kitty and Ghostty, from Spotify covers and from local files' embedded pictures or cover files. Other terminals show the info view as before.

## [0.9.0] - 2026-09-30

Released as ddmus.

### Changed
- ddmus fills the terminal: a taller window lists more rows on every screen, a wide one lines rows up as a table instead of stretching them, and resizing reflows at once.
- A border frames the screen; `border = false` under `[ddmus]` turns it off.

## [0.8.0] - 2026-09-30

Released as ddmus.

### Changed
- One set of keys on every screen: `q` quits from anywhere, `Esc` only ever goes back, `p` and `n` skip tracks, and `/` is only ever search (the filter, in the queue).
- The key bar's labels no longer use `/` to join keys.

### Removed
- The mono key, and the far seek outside the queue.

### Fixed
- Spotify's long rate-limit blocks no longer hang album opens. While a block lasts ddmus sends Spotify nothing, and it waits the block out across restarts.

## [0.7.0] - 2026-09-30

Released as ddmus.

### Added
- The queue view works under the library: shuffle, repeat, play next, track info, queue editing, lyrics, EQ presets, speed and jump to a time.
- The settings panel's SRC names the playing track's source.
- Every view lists the keys that work there in a bar at the bottom, replacing cliamp's keymap overlay.

### Removed
- Favorite (`n`) in the queue.

## [0.6.0] - 2026-09-30

Released as ddmus.

### Changed
- Renamed from omatunes to DaphnisDuck's Music Player, `ddmus` for short, because omatunes is another player's name. The binary, the config and data folders, the config section (`[ddmus]`), the media-key name and the GitHub repository all changed. Settings and library move once, by hand: see [docs/ddmus/files.md](docs/ddsonic/files.md#moving-from-omatunes-before-v06).

## [0.5.0] - 2026-09-29

Released as omatunes. A cleanup release with no new sources.

### Changed
- Syncs are faster and quieter: a sync writes only what changed, and skips rereading saved albums and liked songs when their count and newest item are unchanged.
- The keymap shows only the keys that work.

### Fixed
- YouTube Music enrichment no longer stops for good at one track it cannot read, and a playlist whose sampled videos all refuse keeps its synced tracks.

## [0.4.0] - 2026-09-29

Released as omatunes.

### Added
- YouTube Music: your playlists and Liked Music sync into the catalog, signed in through browser cookies or your own Google OAuth client. Each track's artist, album and year is read in the background, giving YouTube Music its own Albums and Artists.

## [0.3.0] - 2026-09-29

Released as omatunes.

### Added
- Search as you type across Spotify, local files and radio stations, offline, with operators such as `artist:` and `source:`.
- All Music: every source's albums and artists in one list each.

## [0.2.0] - 2026-09-29

Released as omatunes.

### Added
- A local SQLite catalog of the Spotify library and the music folder, synced in the background, so browsing a large library is instant and works offline. `r` syncs by hand.

## [0.1.0] - 2026-09-29

Released as omatunes. The first release of the fork, based on cliamp just after its v2.3.0.

### Added
- Library navigation: Music → Spotify, Local, Radio and Search, with vim-style keys, above cliamp's player, queue, equalizer and visualizer.

### Removed
- cliamp's self-updater: `upgrade` refuses to run, because it would install cliamp over the fork.

[Unreleased]: https://github.com/DaphnisDuck/ddsonic/compare/v1.2.0...HEAD
[1.2.0]: https://github.com/DaphnisDuck/ddsonic/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/DaphnisDuck/ddsonic/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.0.0
[0.10.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/DaphnisDuck/ddsonic/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/DaphnisDuck/ddsonic/releases/tag/v0.1.0
