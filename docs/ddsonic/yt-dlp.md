# yt-dlp and web page addresses: retired

ddsonic no longer uses [yt-dlp](https://github.com/yt-dlp/yt-dlp). With it go the playback, listing and Save of web page addresses from SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase Cloud Music, and `ddsonic search-sc`, which searched SoundCloud. YouTube went before it ([youtube.md](youtube.md)).

## Why

ddsonic's sources are Spotify, your local music, internet radio and the curated cliamp radio channels. After YouTube's retirement, yt-dlp served none of them: it was used only for other sites' web pages given to ddsonic directly. Keeping it meant keeping an external downloader, its processes and its handling of a browser's cookies, for addresses outside what ddsonic sets out to do. Rather than keep a reduced version, ddsonic removed it.

## What you see now

- **A web page address** of SoundCloud (`soundcloud.com`), Mixcloud (`mixcloud.com`), Bandcamp (`bandcamp.com` and an artist's `*.bandcamp.com`), Bilibili (`bilibili.com`, its subdomains and `b23.tv`) or NetEase Cloud Music (`music.163.com`), with or without `www.` or `m.`, over http or https, and a SoundCloud search (`scsearch:`, `scsearch5:`), is refused with "SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase pages were retired from ddsonic". That covers the command line, the control socket (`ddsonic queue`, for one), a pasted address, a playlist file, a station in `radios.toml` and the queue ddsonic restores at start. Nothing is fetched, and nothing else is played in its place. In a queue that mixes such an address with other tracks, playback stops at it with that message; skip to the next track to go on.
- **`ddsonic search-sc`** says it was retired, as `ddsonic search` does.
- **Save** of such a track says it was retired and downloads nothing.

These are the addresses ddsonic handed to yt-dlp, and no others. A direct audio address on any host (a station's stream, a podcast episode's file, an `.m3u8` HLS stream, an M3U or PLS playlist) is not a web page, and plays as before.

## What stays

- Your local music, Spotify, internet radio (the station directory and `radios.toml`) and the curated cliamp radio channels.
- FFmpeg, for the formats and streams that need it, HLS included. ddsonic still uses it when it is installed.
- Audio you saved earlier, and Save of a downloaded track.

## Your existing files

ddsonic changes none of them:

- **`config.toml`**: a `[soundcloud]`, `[mixcloud]` or `[netease]` section is read past, as it has been since 1.0, when ddsonic stopped offering those sources. ddsonic never edits the file; delete the sections when you like. `[ddsonic] netease_lyrics` is the lyrics lookup, which does not use yt-dlp, and is unchanged ([lyrics.md](lyrics.md)).
- **Playlists**: playlist files, `radios.toml` and ddsonic's own playlists keep these addresses as written. For a station, put its direct stream address in their place if it has one.
- **Saved tracks**: audio you saved from these sites is an ordinary file in your downloads folder (`~/Music/ddsonic` unless you chose another) and stays yours. It plays like any local file, and shows in Local when it is inside your music folder.
- **yt-dlp itself**, if you installed it, is yours to keep or remove: ddsonic never installed it and no longer runs it. Earlier versions could leave a `yt_dlp…` folder with a copy of a browser's cookie database in the temporary folder when yt-dlp was killed; ddsonic does not look for these. Delete any you find.

cliamp's own pages about these sites ([yt-dlp.md](../yt-dlp.md), [soundcloud.md](../soundcloud.md), [mixcloud.md](../mixcloud.md), [netease.md](../netease.md)) are kept as upstream wrote them, and do not apply to ddsonic. So is [plugins.md](../plugins.md), which names yt-dlp among the binaries a Lua plugin may run by default: ddsonic loads no plugins, and its default is FFmpeg alone; yt-dlp is allowed only if you name it in `[plugins] allowed_binaries`.
