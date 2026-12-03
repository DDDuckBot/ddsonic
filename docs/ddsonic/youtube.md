# YouTube and YouTube Music: retired

ddsonic no longer includes YouTube or YouTube Music. The sync of your playlists and Liked Music, their albums and artists, YouTube search, the Google and browser-cookie sign-ins, playback of YouTube addresses and Save of YouTube tracks have all been removed.

## Why

ddsonic is a music player built around one listening experience, shared openly with anyone who enjoys it. It favours depth, reliability, sound quality and a cohesive interface over the number of services it reaches. Its sources are Spotify, your local music, internet radio and the curated cliamp radio channels.

YouTube Music did not fit that. It saw little use, its documented interfaces cannot read a music library (saved albums and followed artists were never reachable), and keeping it working cost a great deal of maintenance. It also needed a browser's cookies or a Google sign-in, and the service's terms raised concerns of their own. Rather than keep a reduced version, ddsonic removed it.

## What you see now

- **The library** has no YouTube Music entry, and search shows no YouTube rows.
- **A YouTube address**, on the command line, through the control socket (`ddsonic queue`, for one), in a playlist file or in the queue ddsonic restores at start, is refused with "YouTube and YouTube Music were retired from ddsonic". This covers `youtube.com` and its `www.`, `m.` and `music.` addresses, `youtu.be`, `youtube-nocookie.com` and `youtubekids.com`, over http or https. Nothing else is played in its place. In a queue that mixes YouTube with other tracks, playback stops at a YouTube entry with that message; skip to the next track to go on.
- **`ddsonic youtube signin`**, **`ddsonic search`** (it searched YouTube) and **`--provider ytmusic`** say that YouTube was retired. `--expand-playlist` is gone.
- **Save** on a YouTube track says it was retired and downloads nothing.

## Your existing files

ddsonic changes none of them:

- **`config.toml`**: a `[ytmusic]`, `[yt]` or `[youtube]` section, `youtube_refresh`, `youtube_playlists` and `provider = "ytmusic"` are ignored. At startup ddsonic names them once, in the status line and the log, and never edits the file. With `provider = "ytmusic"`, ddsonic opens as usual but starts no cliamp radio or other source in its place, even with `auto_play = true` or as a daemon; `--provider` and tracks given on the command line still start as asked. Delete the settings when you like.
- **Sign-ins**: `~/.config/ddsonic/ytmusic_credentials.json` (your Google sign-in) and `ytmusic_classification.json` are no longer read, and are not deleted for you. Delete them yourself. If you created a Google Cloud OAuth client for ddsonic, you can delete it in the Google Cloud console, and you can remove its access to your account in your Google account's security settings.
- **The catalog** (`~/.local/share/ddsonic/library.db`) keeps what YouTube Music synced, unused: it is not shown, searched or played, and it is not removed.
- **Saved tracks**: audio you saved from YouTube is an ordinary file in your downloads folder (`~/Music/ddsonic` unless you chose another) and stays yours. It plays like any local file, and shows in Local when it is inside your music folder.
- **Playlists**: playlist files and ddsonic's own playlists keep their YouTube entries as written.

## yt-dlp

ddsonic still uses [yt-dlp](https://github.com/yt-dlp/yt-dlp), when you have installed it, for the web pages of other sites given to it directly (SoundCloud, Bandcamp, Bilibili, Mixcloud, NetEase Cloud Music), for `ddsonic search-sc`, and to save such a track. None of ddsonic's library sources needs it. Without it, those addresses fail and nothing else changes.

The pages this replaces, which described YouTube Music's setup, sync and enrichment, are in the repository's history.
