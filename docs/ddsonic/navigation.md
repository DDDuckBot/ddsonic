# Library navigation

ddsonic opens on **Music**, a library hierarchy that sits above cliamp's playback chrome.
Now playing, progress, volume, EQ and the visualizer stay where they were.

```
Music
├── Spotify        Albums · Artists · Playlists · Liked Songs
├── Local          Albums · Artists · Genres · Folders · Playlists
├── Radio          Browse Stations (All Stations · cliamp radio · Countries · Genres & Tags) · Favorites · Discover (Trending Stations · Popular Stations · Surprise Me · Lossless · High Quality · Genres & Moods) · Recently Played
├── Sounds         Ambient Sounds · Generated Noise
├── Search
└── Settings       Artwork in Track Info, Metadata Enrichment
```
- **Spotify:**
  - **Albums** are your saved albums.
  - **Artists** are the artists you follow. Each one opens the albums of theirs the catalog knows, with no wait, and a **Full discography…** row that loads all their albums and singles from Spotify. An artist with no albums in the catalog opens the full discography directly.
  - **Playlists** are the ones you own or follow.
  - **Liked Songs** is your saved tracks.
- **Local:**
  - **Albums**, **Artists** and **Genres** come from an index of your music directory: `initial_directory` from config, else `$XDG_MUSIC_DIR`, else `~/Music`. Files are grouped into albums by album tag within a folder (per-disc folders like `CD1` stay one album);
    an album with several track artists is credited to Various Artists and listed under each of them.
  - **Folders** opens the file browser. It lists folders and the audio files ddsonic can play, and leaves out other files such as covers, logs and cue sheets; the header says how many it left out. `f` lists every file, and `f` again only audio, for the rest of the session. Files whose names start with a dot stay hidden either way.
  - **Playlists** are your saved local playlists.
- **Radio:**
  - **Browse Stations** lists the cliamp radio channels and the station directory by country or tag. Once the station directory has been downloaded to your computer, **All Stations** comes first: every station of the directory, A–Z, read from the local copy a page at a time as you scroll, so it opens at once and holds only the stations you have scrolled past. Enter plays the highlighted station on its own. Until the first download, Browse Stations shows the online lists alone. Once downloaded, **Countries** and **Genres & Tags** are read from the local copy too, and nothing is asked online: every country, under its region heading, and every tag, each with the number of stations the copy holds for it, with no limit. A country's or a tag's stations are then all of its stations, A–Z, a page at a time as you scroll, with no limit note; Enter plays the highlighted station on its own. Until the first download they read the directory online, limited as below. Once downloaded, a local list that cannot be read shows its error; it does not switch back to the online list. Once downloaded, search's "Search the radio directory for …" row searches the local copy too: every station with each word you typed as the start of a word of its name or tags, best match first, a page at a time and with no limit. Until the first download it searches online, limited as below.
  - **Favorites** are your starred stations, your own stations and favorite cliamp radio channels, in one A–Z list; a channel is marked `cliamp radio`, and a station of your own, from `radios.toml`, is marked `custom station`. Enter on a station plays it; Enter on a channel queues its songs, as in Browse Stations. A channel with no songs now shows an error rather than playing its live stream; one the channel list no longer has shows "channel no longer available", and one whose list cannot load shows the load error. A favorite is never removed for you: `f` removes it.
  - **Adding a station of your own:** `a` in Favorites asks for the stream's address, then a name, and adds the station to Favorites. Type or paste each, and press Enter; Esc cancels. The address must be a direct `http` or `https` stream address (a station's stream, an `.m3u` or `.pls` playlist), not a web page; it is checked when you press Enter, and one of your stations already playing that stream is refused. Nothing is fetched when you add it: whether it plays shows when you play it. The station is written at the end of `radios.toml` in ddsonic's config folder, as a `[[station]]` section like those you write by hand. The rest of the file is kept as it was, comments included. Search finds the station too. A stream that is both one of your stations and a starred station is listed once, as the starred station. `f` does not apply to them.
  - **Editing or removing a station of your own:** on one of your stations in Favorites, `e` opens the same form, filled with its address and name; change either and press Enter on each, or Esc to cancel. The address is checked as when adding, and one another of your stations already uses is refused. `x` asks `Remove "name"? [y/n]`: `y` removes it, any other key keeps it. Only that station's lines in `radios.toml` change, or go; the rest of the file stays as it was, comments and any other `[table]` included. A station whose `name` or `url` is written under another `[table]` heading is refused, to be changed by hand. A station playing when you edit or remove it plays on until you play something else. `e` and `x` apply to your own stations only: a stream that is both yours and starred is listed as the starred station, and `f` unstars it; removing it from `radios.toml` is then done by hand ([configuration](../configuration.md#custom-radio-stations)).
  - **Importing and exporting stations:** `I` in Favorites asks for the full path of a station file (`~/` is your home folder): a `.toml` file of `[[station]]` sections with `name` and `url`, like `radios.toml` or an export, or an `.m3u`, `.m3u8` or `.pls` playlist. Its stations are added as stations of your own, after the rest of `radios.toml`, all in one save; if the save fails, none is added. A stream is a station's identity, as written: one Favorites already lists (starred or your own) keeps its name and is skipped, as is one the file lists again (the first counts). An entry that is not a direct `http` or `https` stream (a local file, a relative path, a web page) is left out. An HLS playlist (a stream's own `.m3u8`, with `#EXT-X-` segment or variant lines) is no station list and is refused whole; add that stream with `a`. A title with bytes that are not UTF-8 (an older Latin-1 file) keeps its readable part, the bad bytes shown as `�`. A station's name is its title in the file, or its address's host when it has none. With nothing new, `radios.toml` is not touched. `E` asks for a new file ending in `.toml` (shaped like `radios.toml`) or `.m3u`, and writes every station Favorites lists, in its order, readable by you alone; a file that already exists is refused and kept. An address loses its user name and password, its `#` part, query fields that carry a token, key, password or signature (streaming signatures such as Akamai `hdnts`/`hdnea`, Wowza `wmsAuthSign` and nginx `md5` included, and any value with an `hmac`), and a Subsonic or Navidrome stream's `u`, `p`, `t` and `s`; fields joined with `;` are judged one by one. Its other query fields stay. A station whose path itself carries such a token is left out. Favorite channels are no streams, so they are not exported. Both say what they did in counts only, never the file or its stations, and fetch nothing. The file is read only if it is a regular file of at most 1 MB.
  - **Discover** has **Trending Stations**, the directory's 50 most trending stations, opening most trending first (the header says `Most Trending`; `S` sorts them as any station list, and they open most trending first again next time), **Popular Stations**, the directory's 1000 most-voted stations, opening Most Popular (`S` sorts them as any station list, from the stations already listed; when the directory sent 1000, even if a few of them could not play and were left out, it says so above its rows, "Limited to 1000 stations"), and **Surprise Me**, one station drawn at random. Each asks the directory once when you open it, and nothing plays until you press Enter on a station. Back and Enter on Surprise Me draws again. `f` works on their stations as on any directory station.
  - **Lossless** and **High Quality** list the stations by what Radio Browser reports for their codec and bitrate. The station directory's local copy keeps no codec or bitrate, so each list asks Radio Browser when you open it.
    - **Lossless** lists the stations reported as FLAC, in one request.
    - **High Quality** lists those reported as Opus at 128 kbps or more, or MP3 at 256 kbps or more, in two requests (one per codec). These thresholds are provisional. AAC is not listed: the directory reports `AAC` or `AAC+` without the profile, so it cannot tell AAC-LC apart. `OGG` names a container, not Opus, so it is not listed either.
    - Each request asks for the 100 most-voted matching stations, and each station is checked again against the same rule. A list a reply filled says `Limited to 100 stations per request`.
    - Both lists open Most Popular. `S` sorts the stations already loaded and asks nothing.
    - What a list loads is kept for 30 minutes, or until the radio pane is refreshed (`Ctrl+R`): opening it again in that time asks nothing. Leaving a list while it loads stops its requests, and nothing is kept.
    - Above its stations each list says that the codec and bitrate are the directory's report, and that no stream has been checked. Nothing is probed or played until you press Enter.
  - Once the station directory has been imported (see [catalog](catalog.md)), **Discover** also has **Genres & Moods**, read from that local copy alone, a page at a time, A–Z (`S` turns it Z–A). Opening it asks nothing of the network. **Genres & Moods** has two short curated lists: **Genres**, musical styles (Ambient, Jazz, Lo-Fi, Lounge and so on), and **Moods**, what you are listening for (Chill, Focus, Meditation, Relaxation, Sleep). Each entry lists the stations carrying any of its tags, which it names above its stations, matched exactly as the directory spells them in any case; a station tagged for several entries is listed under each. **Browse Stations → Genres & Tags** still lists every tag, unchanged.
  - **Recently Played** lists the stations you played from Radio, most recently played first, each once: a directory station, a station from radios.toml, or a cliamp radio channel (marked `cliamp radio`; its songs count as the channel). Playing a station again moves it to the top. Enter plays it as it was played: a station as that station, a channel by queueing its songs, as in Favorites. A station is recorded when it starts playing, from any Radio list or from search's stations; a stream given on the command line is not. The list keeps the last 200 stations, in `radio_recent.toml` in the config folder, and is never sent anywhere. It keeps its own order: `S` does not sort it. `X` asks, and a second `X` clears it; any other key cancels. Clearing leaves what is playing and the queue alone.
  - **Station Details:** `i` on a station in any list shows what the directory gave for it (tags, country, region, reported codec and bitrate, homepage, stream URL), leaving out what it did not. While that station is the one playing, it also shows the song its stream says is playing and what playback detected in the stream: the codec, sample rate and channels where ddsonic's own decoder reads them (MP3, FLAC, WAV, Ogg Vorbis; an MP3's channels are not read). A stream decoded by FFmpeg (AAC, Opus, HLS) shows nothing detected, and no bitrate is detected. It asks nothing and plays nothing; `Esc` or `i` goes back to the list.
  - **Surprise me in a list:** `z` in a list of stations (a country, a tag, Favorites, Trending, Popular, search results) selects one of that list's stations at random, another than the one selected. Nothing plays until you press Enter. Radio → Discover → Surprise Me still draws from the whole directory.
- **Search:** searches everything the catalog holds as you type; `/` opens it from anywhere. See [search.md](search.md). Without a catalog it is the provider's own search (Spotify if configured, else Local).
- **Settings:** **Artwork in Track Info** shows `On` or `Off`; Enter changes it. The change applies at once and is saved as `artwork` in the `[ddsonic]` section of `config.toml`, with the rest of the file kept as it was, comments included. If it cannot be saved, nothing changes and the status line says why. See [artwork.md](artwork.md#settings). **Metadata Enrichment** shows `On` or `Off` and is saved as `metadata_enrichment` the same way. Turning it on asks first, saying what is sent: artist and title to MusicBrainz, the album kept on this machine, a verified release ID to the Cover Art Archive, and never Spotify tracks; `y` turns it on, any other key keeps it off. Turning it off asks nothing and stops lookups at once. See [musicbrainz.md](musicbrainz.md#turning-it-on-and-off).

Lists sort A–Z as names are written ("The Planets" under T), ignoring case, accents and leading punctuation. Albums open Album A–Z; `S` sorts them in other orders (*Sorting Albums* below). Artists and Local's Genres open A–Z; `S` sorts them too (*Sorting Artists and Genres* below). Radio lists sort the same way by the name they show: Favorites, the cliamp radio channels, and a radio list `S` has put A–Z. Names in other scripts sort by script (Latin, then Greek, Cyrillic, Arabic, CJK), with no language's own rules; names that differ only in case or accents come in a fixed order. A country's or a tag's stations and an online directory search are the directory's 200 most-voted and open Most Popular; when the limit cut the list (the directory sent 200 stations, even if a few of them could not play and were left out), it says so above its rows ("Limited to 200 stations"), and a shorter list says nothing. Countries, grouped by region, open A–Z; Genres & Tags opens Most Stations.

**Sorting Albums:** in Local → Albums and a synced source's Albums (Spotify → Albums), `S` moves to the next order: Album A–Z (the order Albums opens in), Album Z–A, Artist A–Z, Artist Z–A, Newest Release, Oldest Release, in Spotify → Albums Recently Added and Oldest Added, then Album A–Z again. The header names the order (`Albums · Artist A–Z`). The release orders use the release year the source gave (Spotify's release date, a local file's year tag), never a file's or folder's date; albums with no year come last in both, and albums of one year are in title order. When no album in the list has a year, `S` skips the release orders. Recently Added and Oldest Added use the date Spotify gives for when you saved each album, and only once Spotify's ordinary sync has stored its saved albums under this version's rules: an album Spotify gave no date for is stored as unknown, never the time ddsonic synced. A library an earlier version synced may hold that sync time for some albums, with nothing to tell it apart, so it offers no added orders until the next ordinary full read of your saved albums (at most a day of normal syncing); opening or sorting Albums asks Spotify nothing. Albums with no date come last in both, and albums of one date are in title order. When no album has a date, `S` skips the added orders. Local Music offers no added orders: when ddsonic read a file is not when you added the album. Album A–Z and Z–A, and Artist A–Z and Z–A, put Latin names first in both directions, as the radio lists do; under an artist order, each artist's albums are A–Z. `S` behaves as in the radio lists (below): it reorders the albums already listed, plays nothing, shows the new order from its top, and lasts while the list is open; Albums opened again starts Album A–Z, and nothing is saved. `o`, which switched Albums between title and artist, was retired with no replacement key other than `S`. An album's tracks keep their disc and track order, and an artist's albums keep theirs.

**Sorting Artists and Genres:** in Local → Artists and a synced source's Artists (Spotify → Artists), `S` switches between A–Z (the order Artists opens in) and Z–A. In Local → Genres, `S` moves to the next order: A–Z (the order Genres opens in), Z–A, Most Albums, Fewest Albums, then A–Z again. Most and Fewest Albums rank genres by the albums the row counts (`3 albums`), genres of one count in name order. A–Z and Z–A put Latin names first in both directions. The header names the order (`Artists · Z–A`). `S` behaves as in Albums: it reorders the rows already listed, asks nothing of Spotify, plays nothing, shows the new order from its top, and lasts while the list is open; a sync that lands keeps the order and the highlighted row, and the list opened again starts A–Z. Nothing is saved. An artist's albums and a genre's albums keep their order, and `S` does nothing there.

**Sorting radio lists:** `S` moves a radio list to its next order; after the last it comes back to the order the list opened in. The header names the order (`Jazz (1134) · Most Popular`).

| List | Opens | `S` then cycles |
|---|---|---|
| A country's or a region's stations, a tag's stations, online (before the first download) | Most Popular | Least Popular, A–Z, Z–A |
| A country's or a tag's stations, local (once downloaded) | A–Z | Z–A |
| "Search the radio directory", online (before the first download) | Most Popular | Least Popular, A–Z, Z–A |
| "Search the radio directory", local (once downloaded) | Best Match | A–Z, Z–A |
| Trending Stations | Most Trending (the directory's order) | A–Z, Z–A, Most Popular, Least Popular |
| Popular Stations | Most Popular | Least Popular, A–Z, Z–A |
| Countries | A–Z under the region headings | Z–A, Most Stations, Fewest Stations |
| Genres & Tags | Most Stations | Fewest Stations, A–Z, Z–A |
| Favorites | A–Z | Z–A |
| All Stations | A–Z | Z–A |

Countries and Genres & Tags open and cycle the same way online and from the local copy.

Online, the directory searches station names and ranks what it finds by votes; it has no relevance order, so a search opens Most Popular, which is the directory's own ranking. The local copy ranks its matches itself, a word matched in a station's name weighing more than one matched in its tags, and keeps no votes, so a local search opens Best Match and has no popularity orders. Popularity is the directory's votes for a station, the votes its listeners gave it over time, not how often it is played or how it trends; a category's stations are the count the directory gives beside its name. Ranked, ties and the stations or categories the directory gave no number for (they come last) are in name order; a list with no numbers at all keeps all its orders, Most and Least Popular then in name order. A–Z and Z–A put Latin names first, in both directions: a name whose first letter is of another script follows them, and a name with no letter files with them; a ranking has no such split.

Countries under Most and Fewest Stations are one worldwide list of countries with no headings at all. The regions of your own country are no countries, so the ranked orders leave them out; A–Z or Z–A brings the headings back, your country's regions first under its heading. In Favorites `S` sorts every row, stations and favorite channels together, A–Z or Z–A; it needs two rows. Each row keeps its source: Enter on a channel plays the channel, `f` unstars a station or a channel from its own favorites. Favorites keep no votes, so they have no popularity orders.

Genres & Tags lists the directory's tag index as the directory gives it: every tag, a tag with no stations included, each with the directory's full count (broken stations counted, as the directory counts them by default), each spelling its own row ("jazz", "Jazz" and "jazz " are three tags), each asking the directory for the stations with exactly that tag, as written. The directory itself matches tags without regard to case, so "jazz" and "Jazz" list the same stations. A tag name shows as written, unless the terminal would not show it as it is: a name with control characters, spaces at either end, an empty name or a name starting with `"` shows quoted, its control characters escaped (`"jazz\x1b[31m"`), so no two tags look the same and none can write to the terminal.

Once the station directory has been downloaded, Countries and Genres & Tags list the local copy's own index instead. Its tags are as the copy keeps them, in lower case, so "jazz" and "Jazz" are one tag there. Each count is the number of stations of the copy in that country or with that tag, each station counted once. Stations with no country are in All Stations but under no country. Your own country's regions are listed only online: the local copy names regions by code, not by the names the online directory gives them.

All Stations, a local country's or tag's stations and a local directory search are the exception: they hold only the stations scrolled past, so `S` reads them again from their top in the next order, from the local copy (nothing is asked online), and plays nothing. Their Latin group is the names that start with a digit or a Latin letter: a name of digits followed by another script ("1 Радио") files with the digits there. `End` goes to the last station read so far; the next ones follow, and Down at the last one waits for them instead of wrapping to the top.

In any other list, `S` sorts the rows already listed: it asks the directory nothing, plays nothing and leaves the queue as it is, and shows the new order from its top, the first row highlighted. A reload of the list (a retry, a reread) keeps the order and the highlighted row. Enter then plays the station in the list as shown. The order lasts while the list is open, through Back from a list opened from it; a list opened again starts in its opening order, and nothing is saved between sessions. `S` is not offered, and does nothing, in Favorites with fewer than two rows, the cliamp radio channels (they keep their order), Surprise Me, search results, other sources' lists except their Albums, Artists and (Local) Genres, and a list still loading or that failed to load. Starting with the live channels queued (auto-play) keeps cliamp radio's own order.

Enter on a track replaces the queue with the list it's in and starts at that track, the way an album plays. The library stays on screen.

## The catalog and sync

Spotify and Local browsing read from a local catalog (`~/.local/share/ddsonic/library.db`), so lists open instantly and work offline; your radio stations are in it too, for search. Spotify syncs at startup when its last sync is older than its refresh setting, Local re-indexes changed files at every startup, and `r` syncs the source you're browsing. The header shows each source's status (`↻ syncing`, `✓ synced 2m ago`, `sync failed · cached`). See [catalog.md](catalog.md) for what's cached, failure safety, and the `[ddsonic]` settings.

## Keys

Each view's keys are in one table: `Ctrl+K` opens it as the keymap, which lists every key that works there, and only those. The bar at the bottom shows the same table at one of three levels, cycled with `Ctrl+G`: Full, the whole table, wrapping onto more lines when the keys don't fit on one; Minimal, the essentials (moving, open or play, back, search or filter, pause, `Tab`, `q`, `Ctrl+G` and `Ctrl+K`), in fewer lines; and Off, no bar. Off is remembered in `hide_help_bar`; see [keybindings.md](../keybindings.md). The Add or Edit Station form and the Remove Station question keep all their keys in Minimal. After `X` in Recently Played asks, Minimal shows `X Confirm clear` too. While you type a search or fill in the form, or while the question is open, `Ctrl+K` does not open the keymap; `Esc` first. Keys that share a row are separated by spaces (`j k`, `[ ]`, `Esc h`); a `/` in the bar is always the `/` key, search (the filter, in the queue). A terminal too short for the whole bar keeps at least three rows for the list and shows the bar's first lines (the queue first takes rows from the visualizer); how the screen uses its size is in [layout.md](layout.md).

### Library

| Key | Action |
|---|---|
| `j` `k` / `↓` `↑` | Move (wraps) |
| `g` `G` / `Home` `End` | Top / bottom |
| `Ctrl+D` `Ctrl+U` / `PgDn` `PgUp` | Page down / up |
| `l` `Enter` `→` | Open, or play |
| `f` | On a station from the radio directory, or a cliamp radio channel with songs: add it to Radio → Favorites, or take it out |
| `a` | In Radio → Favorites: add a station of your own |
| `e` `x` | In Radio → Favorites, on a station of your own: edit it, remove it (`y` confirms) |
| `I` `E` | In Radio → Favorites: import stations from a file, export Favorites' stations to a new file |
| `i` | On a station: Station Details |
| `z` | In a list with more than one station: Surprise me, select another of its stations at random |
| `X` | In Recently Played: clear it (press twice) |
| `S` | In Albums (Local, Spotify): next order, see *Sorting Albums* above. In Artists (Local, Spotify) and Local → Genres: next order, see *Sorting Artists and Genres* above. In a radio list that sorts (All Stations, a country's or a tag's stations, a directory search, Trending, Popular, Lossless, High Quality, Favorites, Countries, Genres & Tags): next order, see *Sorting radio lists* above |
| `h` `Esc` `Backspace` `←` | Back; at Music, nothing |
| `q` | Quit |
| `/` | Search |
| `r` | Sync the source you're browsing now (everything, at Music) |
| `Space` | Play / pause |
| `Tab` | Show the queue |
| `p` `n` | Previous / next track |
| `s` | Stop |
| `+` `-` | Volume |
| `Ctrl+G` | Key bar: Full, Minimal, Off |
| `Ctrl+K` | Keymap: every key of this view |

`f` works on the highlighted station, whether or not anything is playing: in All Stations, in a country's or a tag's list, in the results of "Search the radio directory", in Favorites, and on a starred station among search results. The key bar shows `f Favorite`, or `f Unfavorite` when the station is already a favorite, and shows neither on a row that is neither a directory station nor a channel: a menu, a station from radios.toml, a track. A station is saved under the directory's name for it and its stream address. `f` also works on a cliamp radio channel that has songs: on its row in Browse Stations → cliamp radio, on a channel in Favorites, and on a favorite channel among search results. A channel is saved by its ID, under the name it had when you starred it, in `radio_channel_favorites.toml`, apart from the station favorites; a channel renamed later stays one favorite under its saved name. Channel favorites are kept in the library only: `f` on a queued channel does nothing. Favorites and search follow as soon as the change is saved: unstarred in Favorites, a station leaves the list. Saving happens in the background, so ddsonic stays responsive even while another ddsonic is writing the favorites file; until a station's change is saved the key bar (in Full) and the keymap show no `f` for it, and a second `f` on it does nothing. Minimal never shows `f`.

On an error screen, Enter retries.

**Signing in to Spotify.** When Spotify needs you to sign in (the first time, after `ddsonic spotify reset`, or when Spotify has revoked the sign-in), the heading reads `Spotify sign-in required`, and Spotify's menu starts with **Sign in to Spotify**. Enter there, or on an empty Spotify list that reads "Sign-in required. Press Enter to sign in.", opens the sign-in in your browser; if no browser opens, the screen shows the address to open by hand. Its rows are one link to the whole address, for terminals that can open or copy a link, and the line above them says to click (or Ctrl+click) the link rather than select the rows. Selecting the rows with the mouse picks up the line breaks and padding between them, and a browser that keeps those in the pasted address sends Spotify a damaged one, which it may refuse with an error that names some other cause, such as "Only code_challenge_method S256 is supported". This fallback is best-effort: a terminal or multiplexer without link support may leave no usable way to take the address by hand; and below 80×20 not all of the address's text is on screen, though the link still carries all of it. The rest of the library stays usable meanwhile, and leaving the screen does not cancel the sign-in. When it succeeds, Spotify syncs at once and the lists fill when the sync ends; when it fails, the prompt stays and a line says why. What was cached before stays browsable throughout (`Spotify sign-in required · cached`). Spotify's own search and its playlist picker show the same prompt when a call is refused: Enter signs in, a search then runs again by itself, and a track you were adding to a playlist is not added until you ask again. A change you asked for stays with the sign-in that stood when you asked: if you sign in again before it starts or while it is under way (several tracks being added, a new playlist and its first track), what was done stays done, the rest is not sent, and the message says so. It says "was not added" only when that is certain; after a timeout or a lost connection it says the track may or may not have been added, and to check the playlist.

Three things about timing. If you ask to sign in while ddsonic is still setting Spotify up from the stored sign-in, the browser opens only once that attempt has ended, and not at all if it worked; Esc is not needed, and nothing is lost by waiting. While the browser sign-in is open, Spotify's sync says a sign-in is in progress instead of trying the stored sign-in beside it; the sync runs by itself as soon as you have signed in, also when an older sync was still running. And a track that was being opened at the moment its session was replaced by the sign-in fails with "the session changed while the track was opening": play it again. A track that was already playing keeps playing.

An empty Spotify list says which of four things it is: "Sign-in required. Press Enter to sign in."; "Syncing your library…" while the first sync runs; "Couldn't sync Spotify. Press r to retry." when the sync failed for another reason (the heading then reads `sync failed`, or `sync failed · cached` when there is a cache to browse); and "Nothing here." when the account has nothing in that list.

In search results, `/`, `Esc` and `h` return to the query, and `Shift+←` `Shift+→` show the previous or next source's tab (also while typing); while typing, Enter or Tab moves to the results, `Esc` closes search and `Ctrl+U` clears the query. See [search.md](search.md).

### Queue

`Tab` shows the queue (Now Playing): the tracks playing, with the settings panel beside them. `Tab`, `Esc` or `b` returns to the library.

| Key | Action |
|---|---|
| `j` `k` / `↓` `↑`, `g` `G`, `PgUp` `PgDn` | Move, as in the library |
| `Enter` | Play the selected track |
| `Space` | Play / pause |
| `←` `→` | Seek 5 seconds; `Shift+←` `Shift+→` seek by the large step |
| `p` `n` | Previous / next track |
| `s` | Stop |
| `+` `-` | Volume |
| `/` | Filter the queue |
| `z` | Shuffle on / off |
| `r` | Repeat: off, all, one |
| `a` | Play the selected track next (again to take it back) |
| `A` | Up next: the tracks queued with `a` |
| `x` / `X` | Remove the selected track / clear the whole queue, stopping playback; `Ctrl+Z` undoes it until the queue next changes |
| `f` | On a queued station from the radio directory: add it to Radio → Favorites, or take it out (a `★` marks a favorite, however the station was queued) |
| `Shift+↑` `Shift+↓` | Move the selected track up / down |
| `e` | Next EQ preset |
| `v` | Next visualizer (saved as `visualizer` in config.toml) |
| `[` `]` | Speed down / up |
| `i` | Track info, with the album's artwork where the terminal can draw it ([artwork.md](artwork.md)) |
| `y` | Lyrics |
| `Ctrl+J` | Jump to a time |
| `q` | Quit |
| `Ctrl+G` | Key bar: Full, Minimal, Off |
| `Ctrl+K` | Keymap: every key of this view |

Track info, lyrics, Up next and Jump open over the queue; `Esc` returns to it.

`q` quits ddsonic at once from every library screen, the queue, and the overlays over it; only where you are typing (search, the queue filter, Jump) is it a letter. `Esc` always goes back one step (overlay → queue → Library, results → query → closed search, a list → its parent) and never quits. `r` means repeat in the queue and sync in the library.

Mono has no key while the library is enabled, and 1.0 removed `--mono` and `ddsonic mono`; `mono = true` in config.toml still turns it on, and the settings line shows `[M]` while it is.

The settings panel shows the queue's settings: **SRC** is the playing track's source (`[Spotify]`, `[Local]`, `[Radio]`), then volume, EQ, shuffle, repeat and speed. It is display only; the keys above change it. For a track the library didn't start (a file or URL given on the command line, the file browser, a provider's own search), SRC shows what the track's path tells, or nothing.

## Disabled cliamp keys

Keys that jump to other parts of cliamp are disabled, including provider switching (`S`, `R`, `L`, `N`, …; `S` sorts Albums, Artists, Local's Genres and the radio lists that sort, see above), the pickers (`t`, `Ctrl+V`, `d`), the full-screen visualizer (`V`), `u`, `w`, the playlist manager and the favorite-tracks playlist (their `p` and `n` are previous and next here; `f` stars radio stations, see above), Mono (`m`), Metadata (`Ctrl+I`, which terminals send as Tab) and `?` (the player's keymap key). `Ctrl+K` opens the keymap here too, listing the view's whole table, as it does over cliamp's own screens.

Each view's keys come from one table in `ui/model/library_keymap.go`: the library's own keys, then the cliamp keys it passes through. The gate passes exactly the cliamp keys the table lists, and the key bar (in Full) and the keymap show the same table, so a cliamp key works in a view if and only if its table lists it. Minimal shows the table's rows for the keys in `libMinimalKeys`. The library's own keys are handled in `handleLibraryKey` (`ui/model/library_nav.go`); a new one needs a row in the table too. To bring a cliamp key back, add a row to the view's table.

## Sleep timer

`Z` (Shift+Z) sets the sleep timer, in the library and the queue: each press steps through 15, 30, 45, 60 and 90 minutes (or the presets you configure, below), then off. Each choice counts from the moment you press it, so pressing again sets a new time from now. The header shows the time left (`[Sleep 23m]`, and seconds in the last minute); in a narrow window the header's other badges, or the library's path, give way to it first.

When the time is up, playback pauses: the track, its position and the queue stay as they were, and `Space` resumes. For the last 30 seconds before that the music fades out, reaching silence at the moment it pauses, by the clock, even if playback stalls during the fade. The fade does not change your volume setting. If a track is still starting when the time is up, it stays silent and pauses as soon as it has started. If playback is already paused or stopped, the timer just ends.

During the fade, turning the timer off or choosing another time brings the sound straight back. So does any volume or playback command, from a key, the media keys (MPRIS) or `ddsonic` commands: volume up or down (even at its limit), play, pause, stop, next, previous, seeking, picking a track, a list, an episode or files to play, opening a URL, jumping to a queued track (also from a plugin), clearing the queue or removing the track that is playing, and adding or queueing tracks when nothing is playing. A command counts the moment it is accepted, even when its tracks arrive later; their arrival does not count on its own, and a command that is refused does not count. These also turn the timer off. Moving around the lists, typing a search, adding or queueing tracks while music plays, and the queue moving on by itself do not. Before the fade starts, nothing but `Z` changes the timer.

The fade's length is `sleep_fade_seconds` in the `[ddsonic]` section of config.toml: whole seconds from 0 (pause without a fade) to 3600, 30 by default; another value keeps the default. The timer is not kept when ddsonic quits.

From a script or another terminal, `ddsonic sleep MINUTES` sets the running player's timer to that many whole minutes from now (1 to 1440), `ddsonic sleep off` turns it off, and `ddsonic sleep status` (or just `ddsonic sleep`) prints the time left, for example `Sleep timer: 23m left`, with `, fading` during the fade. To start with the timer already set, run `ddsonic --sleep MINUTES`. These set the same timer as `Z`: the same badge, fade, pause and cancellation. Setting a time or turning the timer off during the fade brings the sound straight back, as `Z` does; reading the status changes nothing. After a time set this way, `Z` steps to the first preset longer than it. Scripts can use the control socket's `sleep` operation directly: `ddsonic remote call sleep --params '{"name":"start","value":30}' --wait`, with `"name":"off"` or `"name":"status"`; its result's `sleep` object has `active`, `remaining_seconds` and `fading`.

The presets are `sleep_timer_presets_minutes` in the same section, an array of whole minutes from 1 to 1440 (a day), in increasing order without repeats, for example `sleep_timer_presets_minutes = [1, 2, 5]`. Any other value, an empty array included, keeps the default presets, as does leaving the key out; to restore the defaults, delete or comment out the line, or set `[15, 30, 45, 60, 90]`. The fade works the same with any preset: a fade longer than the time left starts at once and still ends at the moment playback pauses. To try the timer out quickly, set `[1, 2, 5]` with `sleep_fade_seconds = 30`: the first press of `Z` pauses playback a minute later, after a 30-second fade.

## Sounds

**Sounds** holds **Ambient Sounds**, recordings that loop until you stop them, each downloaded the first time it plays, and **Generated Noise**, which plays white, pink, brown or gray noise until you stop it. A sound plays like a track, with the same keys, volume, EQ and sleep timer, and search finds it in its own tab; see [sounds.md](sounds.md).
