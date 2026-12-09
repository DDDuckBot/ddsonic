# Search

Press `/` at Music or in any other menu, or open **Search** at Music, to search everything the catalog holds: your Spotify library, your local music and your radio stations, and with them the Sounds. Results appear as you type, and search works offline. On a library of 26,000 local tracks and 4,800 albums, typing a query took about 2 ms per keystroke typically and under 30 ms at worst (for two-letter prefixes such as "th").

## Keys

| Key | Where | Action |
|---|---|---|
| `/` | At Music or in another menu | Open search, or return to it, with your last query (in a list, `/` filters the list: [navigation.md](navigation.md#filtering-a-list)) |
| Typing | Query | Search as you type; every key is text, including `j`, `q`, `s`, `?`, `H` and space (`?` in an empty query opens Search's help) |
| `Backspace` `Shift+Backspace` | Query | Delete the character before the cursor |
| `Enter` `↓` `Tab` | Query | Move into the results (or to the query's error) |
| `Esc` | Query | Close search |
| `Ctrl+U` | Query | Clear the query |
| `/` `Esc` `h` | Results | Back to the query |
| `Enter` | Results | Open or play the highlighted result |
| `Shift+↑` `Shift+↓` | Query, results | Show the previous or next source, wrapping around at either end |
| `Shift+←` `Shift+→` | Query, results | Show the previous or next result type of the source, wrapping around at either end |
| `?` | Results, empty query | Search's help: these keys and the query language; `Esc` or `?` closes it, leaving search as it was |

## Results

Results show one source at a time, narrowed to one type of result or All. Search is three rows: the source selector, the query, then the type selector, each on a row of its own at any window width:

```
  Spotify  [Local]  Radio  Sounds
  Search: beethoven sym
  [All]  Artists  Albums  Tracks
```

The source selector lists every source you have set up, in the order the Music root lists them: Spotify and your other synced music sources, then Local, Radio and Sounds. The sources stay put while you type: a source with no matches is dimmed, not hidden. The first time you search, the first source with matches is shown; after that, search keeps showing the source you are on, whatever you type, until you choose another with `Shift+↑` or `Shift+↓`. Choosing a source starts it at All types.

The type selector lists All, then the types of result the shown source can really have: Artists, Albums and Tracks for Local; those and Playlists for Spotify. Radio has only Stations, and Sounds only sounds, so they show no type selector, and the results follow the query. `Shift+←` and `Shift+→` choose the type. A type shows only its own results, then the rows that search beyond your library (below); the result under the cursor stays when it is of the new type. The types are what the source can have, not what the query matched, so they stay the same while you type. A type with no matches is dimmed but can be chosen like any other, and the type you chose stays while you type: when the query has none of it, the tab says so, for example "No tracks match in your library". A type you choose before your first search's results arrive stays when they come, if the source they show has that type.

Both selectors work from the query and the results alike: the query, its text cursor and where the focus is stay as they are, and choosing never loads anything. Stepping wraps around at either end. Every source you have set up, and every type the shown source can have, can be chosen, even one with no matches for the current query, so you can choose it for the next. Digits are always text in the query and choose nothing. Each source remembers its cursor while you look at another, and keeps it on the same result when the library syncs; a new query starts every source at the top. On a window too narrow for a selector's options, its row shows the chosen one alone, such as `◂ Spotify ▸`. With a single source set up there is no source selector, and with a single type no type selector; when there is neither, search looks as it always has. `Shift+←` `Shift+→` and `Shift+↑` `Shift+↓` keep their usual meaning (seek far, reorder) in the queue.

`source:` and `type:` are retired from search: typed in the query, such as `source:local` or `type:albums`, they choose nothing and are ignored, and the status line says so and names the selector to use. They stay in the query as you typed them. Inside quotes they are ordinary text.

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

Opening a result works exactly as it does while browsing: an album opens its tracks, an artist their albums, a playlist its tracks. **Enter on a track plays its album from that track.** A Spotify album whose tracks aren't cached yet is fetched first. Offline, or for a track with no album, only the track plays. A station plays as a live stream. On a starred station, and on a station in the radio directory's results, `f` adds it to Radio → Favorites or takes it out; the results follow. A favorite cliamp radio channel, marked `cliamp radio`, queues its songs, and `f` on it takes it out. Channels match by their saved name only: an `artist:`, `album:` or `genre:` term leaves them out, and they show under All and Stations.

A sound plays as it does in Sounds, with the rest of its list queued after it. The Sounds tab lists every recording Sounds offers, whether or not it has been downloaded, and searching downloads nothing: a recording is downloaded only when it first plays ([sounds.md](sounds.md)). Its descriptions are the ones track info shows. A sound is a track with a name and a description: `title:` matches the name, `album:` the list, and an `artist:` or `genre:` term finds none.

Album track lists keep the album order and show track numbers and known durations. For local albums, ddsonic uses `ffprobe` when available to read missing durations for the album you open.

## Beyond your library

Search reads only the catalog, and the Sounds that ddsonic holds itself, so it never waits on the network. A row at the end of a source's tab reaches outside it when you choose it (with a [regular expression](#regular-expressions) in the query, only the imported radio directory's row is offered):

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
| `/Mahler.*Symphony No\. [1-9]\b/` | A regular expression, in any case: "Mahler: Symphony No. 5" |
| `artist:/Mozart\|Haydn/` | A regular expression in one field |

Everything must match. A single letter on its own matches only a whole word: prefix matching starts at the second letter, where the results become useful. Beside a longer word, a single letter is a prefix too, so `ozzy o` finds Ozzy Osbourne as `ozzy` and `ozzy os` do. An operator you type half-way (`artist:`) is ignored until it has a value, and anything that isn't an operator is searched as text. The empty search screen shows the selectors and the query and nothing more: no sentence about what is searched (the chosen source says where), no syntax and no keys. The selector keys are in the key bar, as hint mode allows, and in Search's help (`?` in the results or in an empty query), which starts with the selector keys and this syntax. To narrow to a source or a type, use the selectors ([above](#results)); `source:` and `type:` typed in the query are ignored.

### Regular expressions

A query word that starts with `/` is a regular expression up to the next `/`: `/^(Mahler|Bruckner)/`, `/Symphony No\. (5|6|7)\b/`. It may hold spaces; write `\/` for a slash inside it. A slash inside a word (`AC/DC`) is ordinary text, and so is a pattern in quotes. The syntax is Go's [regexp](https://pkg.go.dev/regexp/syntax) (RE2): no backreferences or lookaround, and no pattern can take exponential time. Matching ignores case unless the pattern starts with `(?-i)`; accents count (`/dvorak/` does not find "Dvořák", while the word `dvorak` does).

Alternation is a plain `|`, typed as it is; the table above escapes it only for Markdown. These work as typed:

```
/Symphony No\. (5|6|7)\b/
artist:/Mozart|Haydn/
```

- **What it matches.** Without a field, any field a result has: an artist's name; an album's title or artist; a track's title, artist, album or genre; a playlist's name; a station's name or tags. With `title:`, `artist:`, `album:` or `genre:` before it, that field alone, as for words. Each pattern and word must match, not necessarily in the same field; ordinary words beside a pattern keep their usual meaning.
- **While you type.** Nothing is searched for a pattern until its closing `/`. A malformed pattern says why in place of the results, for example `invalid pattern /(5|6/: missing closing )`; the rest of the query waits for it too.
- **Order.** Results are A–Z within each section, with favorite stations first, rather than ranked by relevance.
- **Only what ddsonic holds.** A pattern searches the catalog (your synced libraries, local music, catalogued stations), Sounds and your favorite channels, never a service: a tab with a pattern has no **Search Spotify** row, and before the radio directory is imported, no radio directory row either. Once it is imported, **Search the radio directory for "…"** reads it on this machine a page at a time, A–Z or Z–A (`S`), and keeps the stations whose name as listed ("Name · Country") or tags match.
- **Speed.** A pattern reads every row of the kinds it searches, off the screen's thread, and a new keystroke stops it. On a test catalog of 100,000 local tracks a pattern search took 0.15–0.6 s, against tens of milliseconds for words, and reading a directory of 58,000 stations to its end took about 0.4–0.6 s per page of results. A word beside a pattern makes the catalog part quick (about 60 ms there), as the index narrows the rows first.

## Ranking

Each tab ranks its own results. Within each section, a match in the title outweighs one in the artist, which outweighs one in the album, then the genre. Items in your library (saved albums, followed artists, liked and local tracks) rank above ones the catalog only knows of, and an exact title match ranks higher still. Among stations, favorites always come first: favorite channels, A–Z, then favorite stations.

## Without a catalog

If the catalog can't be opened, Search falls back to cliamp's provider search (Spotify if configured, else local files).
