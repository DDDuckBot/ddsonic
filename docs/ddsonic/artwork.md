# Album artwork

`i` in the queue opens the track's info. When the album has artwork and the terminal can draw images, the artwork shows beside the metadata. Nothing else in ddsonic shows artwork.

## Where it comes from

| Source | Artwork |
|---|---|
| Spotify | the album cover (300×300) the catalog stores with each saved album |
| Local files | the picture embedded in the file, else a `cover`, `folder`, `front`, `album` or `albumart` .jpg/.jpeg/.png in its folder |
| Any track with a cover URL (as MPRIS reports it) | that image |
| Radio | with metadata enrichment on: the representative cover of the album a chained Ogg station names for its song, when MusicBrainz confirms one album ([MusicBrainz](musicbrainz.md#station-album-cover)); else none (#38) |
| Other streams | none |

Downloaded images are kept in `~/.cache/ddsonic/artwork` (`$XDG_CACHE_HOME/ddsonic/artwork`), named by a hash of their URL, so each is downloaded once; the folder is trimmed, oldest first, past 100 MB, and can be deleted at any time. Local artwork is read from the files each session.

## Terminals

Artwork uses the Kitty graphics protocol's Unicode placeholders: the image is sent to the terminal once and drawn as ordinary text cells, so it moves, resizes and disappears with the view and leaves nothing behind.

- **Kitty** and **Ghostty**: artwork shows.
- **Other terminals** (Alacritty, WezTerm, Konsole, the Linux console, …) and **tmux**: the info view shows the metadata alone, as before.

## Layout

The artwork sits left of the metadata and keeps its shape: its size in cells comes from the terminal's cell size in pixels (assumed twice as tall as wide until the terminal reports it). It takes at most half the width and leaves the metadata at least 32 columns; smaller than 8 rows, it is left out.

## Settings

**Settings → Appearance → Artwork in Track Info** in the Library turns artwork on and off. The change applies at once: turned off, the info view shows no artwork and the terminal's copy of the image is freed; turned on, artwork loads at the next `i`. It is saved to `config.toml` as below, and only that line changes. A save that fails changes nothing and says why on the status line. In a terminal that cannot draw images, the setting is still saved, for a terminal that can.

```toml
# at the top of the file, before any [section]
# never show artwork (default: true, in terminals that can)
artwork = false
# take metadata enrichment in Track Info (default: false)
metadata_enrichment = false
```

`metadata_enrichment` is off by default. Off, Track Info shows the source's own metadata and artwork, or none, and ends with a muted "Metadata enrichment disabled"; Station Details does not. On, the line is gone, and Track Info looks the track playing up on MusicBrainz: it shows the recording MusicBrainz identified and, only for a verified release, the release, and for a local track with no artwork of its own, that release's Cover Art Archive front cover, held in memory only. [musicbrainz.md](musicbrainz.md) says exactly what is sent where (#297).

## For contributors

- `artwork/` resolves a `playlist.Track` to a `Ref` (a URL, an image file, or a local audio file) and loads it: the disk cache and download, embedded pictures and cover files, decoding, and scaling to at most 512 px. A new source is a new case in `Resolve` or `Loader.Load`.
- Live radio's order is ready for when a source is permitted (#38): album artwork reliably identified for the recording playing now (a `RecordingArtworkMsg`, taken and shown only while that station plays that stream title, and forgotten when playback starts anew), then the station artwork permitted for that station, then nothing. Station artwork reaches the view only through `stationArtworkMsg`, which is unexported in `ui/model`; track metadata never sets it, so a `provider_meta` key in `favorites.toml` or sent over IPC cannot turn it on. `artwork.Candidates` gives the order; the info view shows the first candidate not known to have no image. A candidate whose load failed for now (a network error, not "no image") is passed over to the next one until the view is next opened, when it is tried again first. Both are taken only with `metadata_enrichment` on; off, the info view shows the track's own artwork or none. Nothing sends either message yet.
- A station's own artwork for its current song is read but not shown (#38). In the `key=value` ICY `StreamTitle` envelope some stations send (`text`, `song_spot`, `cartcutId`, `amgArtworkURL`), the `amgArtworkURL` value is kept beside the title. It is kept only when it is the one `amgArtworkURL` of a well-formed envelope and an absolute `http` or `https` address with a host and no credentials. It belongs to the same report, pipeline and revision as its title, so the next song or an ICY report without it clears it; an Ogg comment or a now-playing poll of the same title leaves it. A change of artwork alone does not restart the MusicBrainz lookup. A URL anywhere else, in an ordinary title or in `StreamUrl`, is never taken as artwork. Nothing retrieves or shows the address, and the displayed title is unchanged.
- A chained Ogg Vorbis station's album for its current song is read but not shown as text (#38). Each logical stream's `ALBUM` comment, from the same comment header as its `TITLE` and `ARTIST`, is kept beside the title under the same pipeline and revision. It is taken only when there is one distinct value that is not blank, is valid UTF-8 with no control characters, and is at most 512 bytes. The next song, or an Ogg report of the same title without an `ALBUM`, clears it; an ICY title or a now-playing poll of the same title leaves it, so a stream that sends both ICY and Ogg metadata does not have one undo the other. It is used to identify the song's album for the [station album cover](musicbrainz.md#station-album-cover), only with metadata enrichment and artwork on and Track Info showing the station. The displayed title is unchanged, and no other comment is read: not MusicBrainz IDs, not ISRC, not embedded pictures. Ogg FLAC, Ogg Opus, native FLAC and HLS streams report no album.
- `artwork/` decodes PNG, JPEG and GIF, told apart by their bytes. Every image, whichever way it came (a file, an embedded picture, a download, the cache or a Cover Art Archive cover), is decoded once by `Decode`, which first checks its header (at most 10 MB, a supported format, at most 8,000 px a side) and then decodes it whole. An embedded picture or cover file that does not decode, a damaged body included, is passed over for the folder's next cover file. A download is cached only once it has decoded. A cached file that does not decode is dropped and fetched again once, in the same load. Redirects from https to http are refused.
- Ordinary remote artwork (a provider's cover URL) is fetched with `artworkClient`: a 20 s limit, no https→http redirect, and the environment's proxy resolved for each request as the MusicBrainz lookup resolves it (`httpclient.NewEnvProxyTransport`: `HTTP(S)_PROXY`, else `ALL_PROXY`, with `NO_PROXY`, http(s) or socks5(h)). A setting that applies but cannot be read, or SOCKS5 credentials, fail the fetch rather than letting it go directly. Audio streaming keeps its own transport, and the guarded fetch below is unchanged.
- `artwork.Guard` is the fetch for an image from an approved source, such as radio artwork (#38). The station album cover uses it as the Cover Art Archive client's transport (`Guard.RoundTripper`), approving only `coverartarchive.org` and `archive.org`. Set on a `Loader`, it fetches only http(s) URLs without credentials whose host its `Allow` approves (none when `Allow` is nil), checks every redirect the same way (at most 5, never from https to http), resolves the host itself and connects only to the address it checked, and only when every address the host resolves to is public (`PublicAddr`). It never uses a proxy and never goes around one: a fetch a proxy applies to (`httpclient.EnvProxy`: `HTTP(S)_PROXY`, else `ALL_PROXY`, with `NO_PROXY`) is refused, and so is one whose proxy setting applies but cannot be read. A refusal is `ErrRefused`, and a refused URL is not read from the cache either. Whether a source may supply an image at all is the caller's decision, made before it builds the `Ref`.
- `ui/kittyimg/` is the protocol: sending an image (as PNG, which keeps transparent covers' colors), giving it a virtual placement (removing the old ones first), deleting it, and the placeholder rows. Nothing else writes graphics sequences.
- `ui/model/library_info.go` runs it: opening `i` starts a background load, which also builds the sequence that sends the image, so the UI never encodes; results are kept for the session by artwork key (the view shows only the selected track's, so a late result never lands on another track). A hook at the end of `Update`, for the messages that can change the artwork's box (keys, resizes, the cell size, a finished load), sends the image once, places it anew when its box changes, asks for the cell size again after a resize, and frees the image before ddsonic quits; `main` frees it too when a signal ends ddsonic without reaching `Update`.
