# Search

Press `/` anywhere in the library to search everything the catalog holds: your Spotify library, your local music and your radio stations, and with them the Sounds. Results appear as you type, and search works offline. On a library of 26,000 local tracks and 4,800 albums, typing a query took about 2 ms per keystroke typically and under 30 ms at worst (for two-letter prefixes such as "th").

## Keys

| Key | Where | Action |
|---|---|---|
| `/` | Anywhere in the library | Open search, or return to it, with your last query |
| Typing | Query | Search as you type; every key is text, including `j`, `q` and space |
| `Enter` `↓` `Tab` | Query | Move into the results |
| `Esc` | Query | Close search |
| `Ctrl+U` | Query | Clear the query |
| `/` `Esc` `h` | Results | Back to the query |
| `Enter` | Results | Open or play the highlighted result |
| `Shift+←` `Shift+→` | Query, results | Show the previous or next source's tab, wrapping around at either end |

## Results

Results show one source at a time, each source in its own tab. The tabs sit under the query:

```
  Search: beethoven sym
  [Local]  Spotify  Radio  Sounds
```

Every source you have set up has a tab, in a fixed order: Local first, then your other music sources, such as Spotify, then Radio and Sounds last. This is not the order the Music root lists them in. The tabs stay put while you type: a tab with no matches is dimmed, not hidden. The first time you search, the first tab with matches is shown; after that, search keeps showing the tab you are on, whatever you type, until you choose another with `Shift+←` or `Shift+→`, from the query or the results. Digits are always text in the query and choose no tab. A `source:` query shows that source's tab. Each tab remembers its cursor while you look at another, and keeps it on the same result when the library syncs; a new query starts every tab at the top. On a window too narrow for every tab, the line shows the shown tab alone, such as `◂ Spotify ▸`. With a single source set up there are no tabs, and search looks as it always has.

Each source finds its own best matches: a large local library cannot crowd another source's matches out of its tab. Within a tab, results come in sections, best match first:

| Section | Shown | What |
|---|---|---|
| Artists | 5 | Followed Spotify artists, local artists, and artists credited on your albums and tracks |
| Albums | 8 | Saved Spotify albums and local albums |
| Tracks | 20 | Liked, playlist, cached-album and local tracks |
| Playlists | 5 | Spotify playlists you own or follow |
| Stations | 5 | In the Radio tab: your favorite cliamp radio channels whose saved name matches, then your favorite radio stations, then the built-in and `radios.toml` stations |
| Ambient Sounds, Generated Noise | All | In the Sounds tab: the sounds whose name or description matches, or the name of their list (`ambient`, `generated`), in the order Sounds lists them |

The tab names the source, so rows do not. A recording held in several sources is a row in each source's tab.

A full section ends in **More…**, which lists up to 200 of that source's matches of that kind, titled with the source (for example, "Spotify tracks").

Opening a result works exactly as it does while browsing: an album opens its tracks, an artist their albums, a playlist its tracks. **Enter on a track plays its album from that track.** A Spotify album whose tracks aren't cached yet is fetched first. Offline, or for a track with no album, only the track plays. A station plays as a live stream. On a starred station, and on a station in the radio directory's results, `f` adds it to Radio → Favorites or takes it out; the results follow. A favorite cliamp radio channel, marked `cliamp radio`, queues its songs, and `f` on it takes it out. Channels match by their saved name only: an `artist:`, `album:` or `genre:` term, a `type:` other than stations, or a `source:` other than radio leaves them out.

A sound plays as it does in Sounds, with the rest of its list queued after it. The Sounds tab lists every recording Sounds offers, whether or not it has been downloaded, and searching downloads nothing: a recording is downloaded only when it first plays ([sounds.md](sounds.md)). Its descriptions are the ones track info shows. A sound is a track with a name and a description: `title:` matches the name, `album:` the list, and an `artist:` or `genre:` term, a `type:` other than tracks, or a `source:` other than sounds finds none.

Album track lists keep the album order and show track numbers and known durations. For local albums, ddsonic uses `ffprobe` when available to read missing durations for the album you open.

## Beyond your library

Search reads only the catalog, and the Sounds that ddsonic holds itself, so it never waits on the network. A row at the end of a source's tab reaches outside it when you choose it:

- **Search Spotify for "…"**, in the Spotify tab, opens that service's own search with your query already running, in place of the library's results. The screen names the service and the query ("Searching Spotify for …", then "Spotify results for …"), since a recording you have locally is often on the service too and its rows carry no source label. There you can find music you haven't saved, and add it to a playlist. On a Spotify album, `S` saves the album to your Spotify library ([below](#saving-a-spotify-album-to-your-library)). `Enter` on an album opens its tracks and leaves playback and the queue alone. `Esc` returns to the same result. From the results, `Esc` goes back to the query, and `Esc` again to your library's results. `Enter` on a track replaces the queue and plays it; inside an album, it plays the album from that track, as the library does. Use `a` to append a track or album, or `q` to queue it next. Stopping playback while an album is still loading cancels the load.
- **Search the radio directory for "…"**, in the Radio tab, lists matching stations from the Radio Browser directory (about 58,000 stations).

### Saving a Spotify album to your library

In Spotify's own search (`Ctrl+F`, or **Search Spotify for "…"** above), select an album and press `S`. ddsonic saves that one album to **Your Library** on Spotify with Spotify's [Save Items to Library](https://developer.spotify.com/documentation/web-api/reference/save-library-items) request (`PUT /v1/me/library`). The status line says when the album is saved. Saving an album that is already in your library changes nothing.

- Saving an album is not the same as adding its tracks to a playlist (`p`) or saving audio to disk, which ddsonic does not do. ddsonic does not remove albums from your library.
- The search stays usable while the album is saved: `Esc` goes back as usual, and you can search again or close the search. None of that stops the save, and its outcome is still reported on the status line, whichever screen is showing, including the playlist picker. If the sign-in has expired and the search is still open, the search also asks you to sign in. `S` waits until the save in flight has finished.
- The request asks for the `user-library-modify` permission, which ddsonic's sign-in has requested since 1.0, with the built-in client or your own `client_id`; ddsonic does not ask for anything new. Whether Spotify grants it to a given sign-in is Spotify's decision: if it does not, the save is refused (below). This request is the one Spotify's [February 2026 migration guide](https://developer.spotify.com/documentation/web-api/tutorials/february-2026-migration-guide) names for Development Mode apps, in place of the removed `PUT /v1/me/albums`.
- The request is sent once, only when you press `S`, and is never repeated by itself. If Spotify is rate limiting ddsonic, the album is not saved and the message says so; while the wait lasts, nothing is sent. If the sign-in has expired or been revoked, ddsonic asks you to sign in, and the album is not saved until you press `S` again.
- If Spotify answers `403 Forbidden`, it did not allow this sign-in to change your library, and the album was not saved. If you use your own `client_id`, check that your account is allowed to use that developer app (Development Mode apps allow only the users listed in its dashboard).
- If the request times out or Spotify answers with a server error, the album may or may not have been saved; check your library in Spotify.
- The library's **Spotify > Albums** list shows the album after the next sync (`r`).

## Query language

| Query | Finds |
|---|---|
| `bee sym` | Every word, as a prefix: "Beethoven Symphony No. 5" |
| `dvorak` | Accents are ignored: "Dvořák" |
| `"new world"` | The words in order |
| `artist:ozawa` | Only in the artist field (also `album:`, `title:`, `genre:`) |
| `album:"the planets"` | A phrase in one field |
| `source:local` | Only one source, and its tab: `spotify`, `local`, `radio` or `sounds` (also `provider:`) |
| `type:album` | Only one kind: `artist`, `album`, `track`, `playlist` or `station` |

Everything must match. A single letter on its own matches only a whole word: prefix matching starts at the second letter, where the results become useful. Beside a longer word, a single letter is a prefix too, so `ozzy o` finds Ozzy Osbourne as `ozzy` and `ozzy os` do. An operator you type half-way (`artist:`) is ignored until it has a value, and anything that isn't an operator is searched as text.

## Ranking

Each tab ranks its own results. Within each section, a match in the title outweighs one in the artist, which outweighs one in the album, then the genre. Items in your library (saved albums, followed artists, liked and local tracks) rank above ones the catalog only knows of, and an exact title match ranks higher still. Among stations, favorites always come first: favorite channels, A–Z, then favorite stations.

## Without a catalog

If the catalog can't be opened, Search falls back to cliamp's provider search (Spotify if configured, else local files).
