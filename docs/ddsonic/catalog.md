# The music catalog

ddsonic keeps your Spotify library and an index of your local music folder in one SQLite database, `~/.local/share/ddsonic/library.db`. The library screens read from it, so lists open instantly and keep working offline. Playback still goes to Spotify, or to the file itself.

## What it holds

- **Spotify:** saved albums, followed artists, liked songs, and the playlists you own or follow, with their tracks. Album track lists are cached as you open albums, and in the background for the rest of your saved albums.
- **Local:** every audio file under the music folder, grouped into albums, artists and genres. The folder is `initial_directory` in `config.toml`, else `$XDG_MUSIC_DIR`, else `~/Music`.
- **Radio:** your favorite stations and the built-in and `radios.toml` stations, so [search](search.md) finds them. They are read from local files at every start, whenever you star or unstar a station and whenever you add, edit or remove one of your own. Browsing Radio → Favorites still reads them directly.
- **Search index:** a full-text index of everything above, kept in step with every change. See [search.md](search.md).
- **YouTube Music**, retired, is no longer synced. What an earlier version synced stays in the file, unread: it is not shown, searched or played, and it is not removed. See [youtube.md](youtube.md).
- **Not in the catalog:** the radio directory (it has its own database; see [below](#the-radio-directory)), local playlists, and an artist's full Spotify discography. These are always loaded live. A Spotify artist page shows the albums the catalog knows at once; its **Full discography…** row loads the rest from Spotify when you open it.

No account passwords or tokens are stored in the catalog: Spotify's credentials stay in `~/.config/ddsonic/` (`spotify_credentials.json`). A radio station's URL is stored as written, so a station URL that carries a password or token puts it in the catalog. The catalog file and its folder are readable only by you.

## When it updates

| Source | At startup | On `r` | After a failure |
|---|---|---|---|
| Spotify | if the last successful sync is older than `refresh` in `[spotify]` (6 hours by default); never with `refresh = "off"` | yes | retries after 1 minute, doubling up to every 30 minutes; with `refresh = "off"`, none |
| Local | always; only files whose size or modification time changed are read again | yes | the same retries |

A Spotify sync first asks for your saved albums' and liked songs' count and newest item (one request each). When both match the catalog, that list is not read again; it is still read in full at least once a day, so renamed titles and new artwork arrive. Playlists are refetched only when Spotify's version marker changed.

`r` syncs the source you're browsing. At the Music root it syncs every source. Syncs run in the background, and the screen refreshes in place when one lands, keeping the cursor on the same item.

**Spotify album tracks:** opening an album whose tracks aren't cached yet loads it from Spotify and caches it. A background fill then caches your other saved albums one at a time, newest saved first, one every 10 seconds. It pauses while you open an album or a sync runs, and when Spotify rate-limits it, it waits as long as Spotify asks (at least 5 seconds, doubling up to 10 minutes).

**Spotify rate limits:** Spotify can block a client for hours when it asks too much (seen: 20 hours on a development-mode client ID). Every "too many requests" answer (HTTP 429) starts a block, for as long as Spotify's `Retry-After` asks, or 60 seconds when it gives no usable wait; a later answer never shortens a block. While a block lasts, ddsonic sends Spotify's Web API nothing: syncs, the fill, album opens, searches and edits fail at once with "rate limited until" and the time. No request waits a rate limit out and is sent again; a failed sync retries when the block ends. A request already on its way when the block starts cannot be called back. Every block, short ones included, is kept in `library.db` (at most 48 hours), so restarting ddsonic does not ask Spotify again early. In this fork, this replaces the retry and backoff on rate limits that the upstream [spotify.md](../spotify.md) and [cli.md](../cli.md) describe.

**Spotify quota:** a development-mode app whose quota is used up gets a 429 that says `QUOTA_EXCEEDED` ([Spotify's quota modes](https://developer.spotify.com/documentation/web-api/concepts/quota-modes)). Spotify gives no reset time for it, and ddsonic does not guess one: it pauses the Web API as for any block, says "quota exceeded (no reset time given)", and stops retrying in the background. No automatic sync, retry or background fill runs, including at the next start, until a sync you start with `r` (or by signing in) succeeds. A quota answer also stops a background sync or background fill already running: the album being filled gets no further page. If the quota mark is written to `library.db` only after a sync you started has begun and that sync succeeds, the mark can outlive it: the next start holds again until another sync you start succeeds. This only pauses automatic work; it never sends more.

**Quitting:** when you quit, ddsonic starts no new Spotify Web API request and waits, up to 5 seconds, for the requests already under way, yours included; one that was just about to be sent may still go out, and is waited for like the others. A block or quota mark one of them brings back is written to `library.db` before the catalog closes; each such write is given up to 2 seconds. The overall five-second wait may expire before all persistence writes finish: one quota answer can take up to three writes, up to 6 seconds. A write that misses its time, a write still running when the five seconds end, an answer that arrives after the 5 seconds, or ddsonic being killed (`kill -9`), crashing or losing power may leave the block or mark unrecorded; the next start then does not know about it. Closing the terminal window is not guaranteed to quit this way.

## The radio directory

ddsonic keeps its own copy of the [Radio Browser](https://www.radio-browser.info/) station directory in a separate database, `~/.local/share/ddsonic/radio-directory.db`. It is downloaded from Radio Browser's published daily export (`radiobrowser_stations_latest.json.gz`, about 6 MiB), and nothing else is requested for it. Your favorite stations and `radios.toml` stations are not part of it, and it never changes them. Until the first copy has been imported, browsing Radio stays online as before. Once it has, Radio → Browse Stations lists **All Stations** from this copy, and Radio → Discover adds **Genres & Moods** from it (see [navigation](navigation.md)); Browse Stations → Countries and Genres & Tags are then read from this copy too, and search's "Search the radio directory" row searches it. ddsonic opens the database once, for all of them, and closes it when you quit.

- **When:** a minute after startup when there is no copy yet, then once a week (`directory_refresh` in `[radio]`) while ddsonic runs. Each install's week is offset by up to a day, chosen once, so installs don't all ask at the same moment. The schedule is kept in the database, so restarting ddsonic does not check again early.
- **How:** each check is a conditional request. When the export is unchanged, nothing is downloaded or rewritten. A changed export is checked in full before it replaces the copy; one that fails the checks is rejected, and the last good copy stays.
- **A much smaller directory:** an export that passes every check but lists more than 25% fewer stations than your copy is held back at first: the copy stays as it was, the status reads `sync failed`, and the next check is a week later as usual (not a retry). It replaces the copy at the third scheduled check that finds a similar export, within 10% of the first one's size, at least a day apart. With the default schedule that is two weeks after it first appeared. Checks you start with `r`, retries after a failed check, and further checks on the same day don't count towards the three. An unchanged export, a rejected one, a much different size, or a normal-sized export starts the count again. A failed or cut-off download changes nothing. An export with fewer than 20,000 stations is always rejected. With `directory_refresh = "off"` nothing is scheduled, so a much smaller directory is never taken.
- **On `r`:** `r` at the Music root or in Radio also checks the directory, at once. A check already under way is not repeated.
- **After a failure:** a retry after 15 minutes, doubling up to once a day, and never sooner than Radio Browser's `Retry-After`. Restarting does not reset the wait. `r` skips the 15-minute-to-a-day wait, but not a `Retry-After`.
- **Quitting** cancels a check or import under way; the last good copy stays, and the cancelled check is not counted as a failure.

Its status shows with the others as `Radio`. Until the first copy has been imported, a failed check reads `✗ Sync failed` alone, not `· cached`: Radio is still browsing online. To start over, quit ddsonic and delete `radio-directory.db` with its `-wal` and `-shm` files.

## Status

While a source syncs, a line under the library's heading shows every enabled source that syncs, in the same order, those with nothing to do included. Showing it asks nothing of any source:

```text
Local ✓ Synced · Radio ↻ Syncing… · Spotify ✓ Current
```

- `↻ Syncing…`
- `✓ Synced`: it synced while the line has been showing.
- `✓ Current`: it synced before, and its next sync is not due yet.
- `Cached`: it synced before, and its next sync is due or it syncs only when you ask.
- `Not synced`: it has never synced.
- `Unavailable`: it is on but cannot sync, such as a radio directory whose database could not open.
- `✗ Sync failed · cached`: the last attempt failed, and you're browsing what the catalog already holds.
- `Sign-in required`: the source needs you to sign in again.

The whole line goes 30 seconds after the last sync finishes. A failure or a needed sign-in then stays on that line while you browse that source. The radio directory's status is also in Settings → Music Sources → Radio → Refresh Now. Details of a failure are in `~/.config/ddsonic/ddsonic.log`.

## Failure safety

A sync either applies completely or changes nothing:

- **Spotify:** if any page of a collection fails, or the library changes while it's being read, that collection keeps what it had.
- **Local:** if the music folder is missing, or is empty while the catalog holds files (an unmounted drive, for example), the index is left as it is. Files under a folder ddsonic can't read are kept too. One exception: when you haven't set a folder and `~/Music` doesn't exist yet, with nothing indexed, Local is simply empty ("No music found in …") rather than failed; ddsonic doesn't create the folder.
- **Sign-in:** a Spotify sign-in that fails because Spotify is unreachable or down is reported as that error, not as "sign-in required". The sync retries by itself. When the sync does need you to sign in (never signed in, reset, or revoked by Spotify), the heading reads `Spotify sign-in required` and Spotify's menu offers **Sign in to Spotify** ([navigation.md](navigation.md)); the catalog keeps what it had. A sign-in Spotify revokes while ddsonic runs is noticed at the next call; the stored credential is replaced only when you have signed in again.
- **Sign-in, two known limits in 1.0:**
  - Spotify hands out a new refresh token with some renewals, and ddsonic stores it only once the renewal has been accepted by a session that is still open. If you quit, or the work is cancelled, in the moment between Spotify issuing it and ddsonic accepting it, the stored sign-in is left as it was, and the next start may ask you to sign in again. The stored sign-in is never left half-written.
  - A session that a sign-in replaces is retired at once: nothing uses it any more. Its network connection is closed by the Spotify library, which can take a while when that library is in the middle of reconnecting (a network fault, say). Until then the old connection, and what belongs to it, stays in memory; several can pile up if you sign in repeatedly during such a fault. They go when the library finishes, or when you quit.

## Settings

In `~/.config/ddsonic/config.toml`:

```toml
[spotify]
# sync Spotify at startup if the last sync is older than this; at least "2h", or "off" (only on r)
refresh = "6h"

[radio]
# check the radio directory this often while running; at least "24h", or "off" (only on r)
directory_refresh = "168h"
```

Settings → Music Sources → Spotify sets `refresh` in `[spotify]`: **Automatic Refresh** saves Every 2 hours (`"2h"`), Every 4 hours (`"4h"`), Every 6 hours (`"6h"`, the default), Every 12 hours (`"12h"`), Daily (`"24h"`) or Manual only (`"off"`), and only into a `[spotify]` section the file already has, as adding one would turn Spotify on. Spotify has no schedule while ddsonic runs, so an interval applies from the next launch; Manual only also applies at once: a failed sync is no longer retried automatically. Changing it sends nothing. A valid period you set by hand shows as it is (`Every 3 hours`), and Enter moves on to the next longer choice. **Refresh Now** shows Spotify's sync status and syncs it now, as `r` on Spotify does: a sync already running serves it, and Spotify's own waits still apply ([navigation.md](navigation.md)).

Durations are strings in Go's format, in quotes: `"30m"`, `"6h"`, `"168h"`. `"off"` and `"0s"` both mean manual: nothing syncs on its own, at startup or later, and a failed sync is not retried; `r` (and, for Spotify, signing in) still syncs, and Spotify's background album fill runs only after such a sync. A value shorter than the minimum, or invalid, keeps the default. A `[spotify]` section turns Spotify on, so add `refresh` only if you use it. These replace `spotify_refresh` and `radio_directory_refresh` in the retired `[ddsonic]` table, which ddsonic no longer reads ([files.md](files.md#the-configtoml-layout)).

Settings → Music Sources → Radio sets `directory_refresh` too: **Directory Refresh** saves Daily (`"24h"`), Every 3 days (`"72h"`), Weekly (`"168h"`), Every 2 weeks (`"336h"`), Monthly (`"720h"`, a fixed 30 days) or Manual only (`"off"`). The change applies at once and sends nothing: the next check moves to the new period after the last one, never sooner than 15 minutes from the change, and a failure's backoff or the server's Retry-After still holds; Manual only stops automatic checks. It covers the Radio Browser directory only: the cliamp radio channel list a launch starts with is fetched as before. A period you set by hand shows as it is (`Every 36 hours`), and Enter moves on to the next longer choice. **Refresh Now** shows the directory's status and checks it now, as `r` does ([navigation.md](navigation.md)).

## Starting over

The catalog can always be rebuilt from Spotify and your music folder. To reset it, quit ddsonic and delete `~/.local/share/ddsonic/library.db`, along with the `library.db-wal` and `library.db-shm` files next to it. The next start syncs everything again.
