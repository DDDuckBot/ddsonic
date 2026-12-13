package model

// ddsonic: album artwork in the track info view (i in the queue).
//
// The artwork package finds and loads a track's artwork; kittyimg draws it.
// For a playing local track without artwork of its own, a cover of the
// release MusicBrainz verified for it follows (metadata_lookup_ddsonic.go).
// For the live station playing now the view shows, best first, the image
// the station named for its song, album artwork identified for the
// recording (RecordingArtworkMsg, or a confirmed album's cover), the
// station's directory favicon (stationArtworkMsg, from inside this package
// only), or nothing (#38, radio_artwork_ddsonic.go). Identified album
// artwork needs metadata_enrichment on, which, off, adds a muted "Metadata
// Enrichment off" to Track Info (#297); the station's own images need
// the artwork setting alone.
// This file lays the info view out with the artwork beside the metadata and
// runs the load: opening the view asks for the selected track's artwork in
// the background, the result is kept for the session under its key, and the
// view shows the image kept under the selected track's key, so a late
// result can never land on another track. One hook at the end of Update
// sends the image to the terminal, gives it a new size when the view's room
// changes, and frees it before ddsonic quits. Without an image-capable
// terminal, or with the root artwork = false, lib.art is nil and none of
// this runs.

import (
	"context"
	"errors"
	"image"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/kittyimg"
)

// artLoadTimeout bounds one artwork load, a download included.
const artLoadTimeout = 30 * time.Second

// Info view layout: the artwork on the left, the metadata on the right.
const (
	// artMetaMinWidth is the metadata's narrowest column beside the
	// artwork; narrower, and the artwork is left out.
	artMetaMinWidth = 32
	// artMinRows is the smallest artwork shown, in rows.
	artMinRows = 8
	// artIndent and artGap are the blank cells left of and right of it.
	artIndent, artGap = 2, 1
)

// artCacheSize caps the decoded artworks kept; each is up to 512×512 RGBA
// (1 MiB) plus its encoded transmission.
const artCacheSize = 16

// artMissSize caps the tracks remembered as having no artwork; the oldest
// is forgotten first and looked up again at its next open.
const artMissSize = 64

// libArt is the artwork state, shared by the model's copies.
type libArt struct {
	id      int // the terminal's image id: 1–255, a 256-color foreground
	load    func(context.Context, artwork.Ref) (image.Image, error)
	images  map[string]*libArtImage // decoded artworks, by Ref.Key
	loaded  []string                // keys of images, oldest first
	missing []artMiss               // keys known to have none and why, oldest first
	busy    map[string]bool         // loads in flight

	// The terminal's cell size in pixels, once it answers; 1×2 until then.
	cellW, cellH int
	queried      bool

	// The image the terminal holds, and its placement.
	sent       string
	cols, rows int
	// writing is true while an image write is on its way to the terminal.
	// Commands from different updates run concurrently, so two writes in
	// flight could reach the terminal in either order; one at a time, each
	// acknowledged, keeps the terminal in step with the latest state.
	writing bool
	// selected is the artwork key the info view wanted at the last sync; a
	// change (a queue replaced under the open view, the next song on a
	// station, a missing image falling back to the next candidate) syncs
	// again.
	selected string

	// recording is the album artwork identified for StreamTitle on the
	// station at Station, kept until playback starts anew.
	recording RecordingArtworkMsg
	// stations is the station artwork permitted for each live station, by
	// its track Path, as stationArtworkMsg set it.
	stations map[string]artwork.Ref
	// faviconAsked is the stations whose directory favicon is being looked
	// up (radio_artwork_ddsonic.go).
	faviconAsked map[string]bool
	// failed is the keys whose load failed for now (not ErrNone) since the
	// info view opened: the view falls back past them to the next
	// candidate, and they are tried again at the next open.
	failed []string
	// provenance is the radio artwork provenance last logged while the
	// info view showed a station; "" when none (radio_artwork_provenance_ddsonic.go).
	provenance string
}

// stationArtworkMsg sets the station artwork for the live station whose
// track Path is station: url, an http(s) URL fetched only through the
// guard, or "" (or anything else) for none. It is unexported so that only a
// source this package wires in can send it: the directory favicon lookup
// (SetStationFavicons); track metadata (ProviderMeta persisted in favorites
// or sent over IPC) never sets station artwork.
type stationArtworkMsg struct{ station, url string }

// RecordingArtworkMsg reports the album artwork reliably identified for the
// recording a live station is playing: URL (an http(s) or file:// URL) for
// the stream title StreamTitle on the station whose track Path is Station.
// It is taken only while that station plays that title, and shown only
// until the title changes, playback stops or another track starts. Nothing
// sends it yet: identifying recordings and the permission to show their
// artwork are owner decisions (#38, #37).
type RecordingArtworkMsg struct{ Station, StreamTitle, URL string }

// artworkWrittenMsg acknowledges an image write: tea.Sequence delivers it
// after the write's raw output.
type artworkWrittenMsg struct{}

// libArtImage is a loaded artwork and the sequence that sends it to the
// terminal, built with the load, off the UI goroutine.
type libArtImage struct {
	img  image.Image
	send string
}

// artworkLoadedMsg is a finished load of the artwork under key.
type artworkLoadedMsg struct {
	key string
	art *libArtImage
	err error
}

// SetArtwork turns artwork on in the info view, loaded with load; nil turns
// it off. Call it after SetLibrary.
func (m *Model) SetArtwork(load func(context.Context, artwork.Ref) (image.Image, error)) {
	if load == nil {
		m.lib.art = nil
		return
	}
	// The id is per process, so two ddsonic in one terminal rarely share it.
	m.lib.art = &libArt{id: 1 + os.Getpid()%255, load: load, images: map[string]*libArtImage{}, busy: map[string]bool{}}
}

// SetMetadataEnrichment sets whether Track Info takes metadata enrichment
// (metadata_enrichment, off by default): identified album artwork
// (RecordingArtworkMsg, a confirmed album's cover). Off, it shows the
// track's own artwork, a station's own, or none, and libInfoHint says
// enrichment is disabled. It turns no source on.
func (m *Model) SetMetadataEnrichment(on bool) {
	m.lib.enrich = on
	m.lookupEnable(on) // metadata_lookup_ddsonic.go
}

// enrichHint is Track Info's last line while enrichment is off.
const enrichHint = "Metadata Enrichment off"

// libInfoHint is the muted line Track Info ends with while metadata
// enrichment is off, or "": not with enrichment on, nor in Station Details.
// infoLines leaves it out when there is no track to enrich.
func (m Model) libInfoHint() string {
	if m.lib.enrich || m.lib.details != nil {
		return ""
	}
	return dimStyle.Render("  " + enrichHint)
}

// ArtworkCleanup returns what frees the image ddsonic left with the terminal,
// or "". main writes it after the program ends, for the ways out (a signal)
// that never reach Update's quit.
func (m Model) ArtworkCleanup() string {
	for _, a := range m.artworkLeft() { // ddsonic: and Settings' (library_settings.go)
		if a != nil && a.sent != "" {
			return kittyimg.Delete(a.id)
		}
	}
	return ""
}

// libArtworkOpen starts loading the selected track's artwork as the info
// view opens, unless it is loaded, loading, or known to be missing. The
// first open also asks the terminal for its cell size.
func (m *Model) libArtworkOpen() tea.Cmd {
	a := m.lib.art
	if a == nil || m.lib.details != nil { // ddsonic: Station Details is text only (#297)
		return nil
	}
	var cmds []tea.Cmd
	if !a.queried {
		a.queried = true
		cmds = append(cmds, tea.Raw(kittyimg.CellSizeQuery))
	}
	ref := m.libArtRef()
	if ref.IsZero() || a.images[ref.Key] != nil || a.isMissing(ref.Key) || a.busy[ref.Key] {
		return tea.Batch(cmds...)
	}
	a.busy[ref.Key] = true
	load, id, parent := a.load, a.id, m.libContext()
	if cover := m.lookupCoverLoad(ref.Key); cover != nil { // ddsonic: metadata_lookup_ddsonic.go
		load = cover
	}
	if cover := m.albumCoverLoad(ref.Key); cover != nil { // ddsonic: radio_album_cover_ddsonic.go
		load = cover
	}
	cmds = append(cmds, func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, artLoadTimeout)
		defer cancel()
		img, err := load(ctx, ref)
		if err != nil {
			return artworkLoadedMsg{key: ref.Key, err: err}
		}
		send, err := kittyimg.Transmit(img, id)
		return artworkLoadedMsg{key: ref.Key, art: &libArtImage{img: img, send: send}, err: err}
	})
	return tea.Batch(cmds...)
}

// handleArtworkMsg keeps a finished load and the terminal's cell size.
func (m *Model) handleArtworkMsg(msg tea.Msg) bool {
	a := m.lib.art
	switch msg := msg.(type) {
	case artworkLoadedMsg:
		if a == nil {
			return true
		}
		delete(a.busy, msg.key)
		switch {
		case m.lookupCoverStale(msg.key): // ddsonic: another playback's, or enrichment went off
		case m.albumCoverStale(msg.key): // ddsonic: another album's, or enrichment went off
		case msg.err == nil:
			a.keep(msg.key, msg.art, m.libArtRef().Key)
		case errors.Is(msg.err, artwork.ErrNone), errors.Is(msg.err, artwork.ErrRefused), errors.Is(msg.err, artwork.ErrUndecodable):
			a.miss(msg.key, missReasonOf(msg.err)) // none, refused or not an image: not asked for again while remembered
		default:
			if isRadioArtKey(msg.key) {
				what := "radio artwork: "
				if strings.HasPrefix(msg.key, albumKeyPrefix) && m.lib.lookup != nil && m.lib.lookup.album != nil && m.lib.lookup.album.want.gen != 0 {
					what = "local album artwork: " // Final Feathers: a Local track's album
				}
				lookupFailureLog(what + radioArtFailure(msg.err)) // no address (Pretty Good Duck)
			} else {
				applog.Info("artwork: %v", msg.err) // tried again at the next open
			}
			if !slices.Contains(a.failed, msg.key) && len(a.failed) < artMissSize {
				a.failed = append(a.failed, msg.key) // meanwhile the next candidate
			}
		}
		return true
	case RecordingArtworkMsg:
		if a != nil && m.lib.enrich && msg.StreamTitle != "" && msg.StreamTitle == m.streamTitle && msg.Station == m.liveStationPlaying() {
			a.recording = msg
		}
		return true
	case stationArtworkMsg:
		if a != nil && msg.station != "" {
			a.setStation(msg.station, msg.url) // ddsonic: radio_artwork_ddsonic.go
		}
		return true
	case uv.CellSizeEvent:
		if a != nil && msg.Width > 0 && msg.Height > 0 {
			a.cellW, a.cellH = msg.Width, msg.Height
		}
		return true
	case artworkWrittenMsg:
		if a != nil {
			a.writing = false
		}
		return true
	}
	return false
}

// keep stores a loaded artwork, dropping the oldest beyond artCacheSize,
// never the one shown (pinned). A dropped artwork loads again if needed.
func (a *libArt) keep(key string, art *libArtImage, pinned string) {
	a.images[key] = art
	a.loaded = append(slices.DeleteFunc(a.loaded, func(k string) bool { return k == key }), key)
	for i := 0; len(a.loaded) > artCacheSize && i < len(a.loaded); {
		if k := a.loaded[i]; k != pinned && k != a.sent {
			delete(a.images, k)
			a.loaded = slices.Delete(a.loaded, i, i+1)
			continue
		}
		i++
	}
}

// missReason is why a key known to have no artwork has none: decisions
// compare it; its text is for provenance only.
type missReason uint8

const (
	missNoCover     missReason = iota // none there (artwork.ErrNone): a 404
	missRefused                       // an unsafe destination (artwork.ErrRefused)
	missUndecodable                   // not an image (artwork.ErrUndecodable)
)

// missReasonOf is the reason a load that failed with err has none.
func missReasonOf(err error) missReason {
	switch {
	case errors.Is(err, artwork.ErrRefused):
		return missRefused
	case errors.Is(err, artwork.ErrUndecodable):
		return missUndecodable
	}
	return missNoCover
}

// String is r in the provenance's words.
func (r missReason) String() string {
	switch r {
	case missRefused:
		return "unsafe destination"
	case missUndecodable:
		return "invalid image"
	}
	return "no available cover"
}

// artMiss is a key known to have no artwork, with why: remembered and
// forgotten together.
type artMiss struct {
	key    string
	reason missReason
}

// miss remembers that key has no artwork and why, forgetting the oldest
// beyond artMissSize, reason and all. A key already remembered keeps its
// place with the latest reason. The decoded images are kept apart, under
// their own cap.
func (a *libArt) miss(key string, reason missReason) {
	if i := slices.IndexFunc(a.missing, func(e artMiss) bool { return e.key == key }); i >= 0 {
		a.missing[i].reason = reason
		return
	}
	a.missing = append(a.missing, artMiss{key, reason})
	if over := len(a.missing) - artMissSize; over > 0 {
		a.missing = slices.Delete(a.missing, 0, over)
	}
}

// missed is why key has no artwork, and whether it is remembered as
// having none.
func (a *libArt) missed(key string) (missReason, bool) {
	if i := slices.IndexFunc(a.missing, func(e artMiss) bool { return e.key == key }); i >= 0 {
		return a.missing[i].reason, true
	}
	return 0, false
}

// isMissing reports whether key is remembered as having no artwork.
func (a *libArt) isMissing(key string) bool {
	_, ok := a.missed(key)
	return ok
}

// libInfoArt returns the selected track's loaded artwork and its key, when
// the info view is open.
func (m Model) libInfoArt() (*libArtImage, string) {
	a := m.lib.art
	if a == nil || !m.showInfo || m.lib.details != nil { // ddsonic: Station Details is text only (#297)
		return nil, ""
	}
	ref := m.libArtRef()
	if ref.IsZero() {
		return nil, ""
	}
	return a.images[ref.Key], ref.Key
}

// libArtRef is the artwork the info view wants for the selected track: the
// first of its candidates not known to have none and not failed since the
// view opened, or the zero Ref.
func (m Model) libArtRef() artwork.Ref {
	a := m.lib.art
	if a == nil {
		return artwork.Ref{}
	}
	track := m.selectedMetadataTrack()
	// ddsonic: a station's confirmed album (radio_album_cover_ddsonic.go):
	// a definitive identity's first of all, a matched one after the
	// broadcaster's (Pretty Good Duck). Off, metadata enrichment adds no
	// album: the station's own artwork, which needs the artwork setting
	// alone (dispatch §11), or none.
	var album artwork.Ref
	if m.lib.enrich {
		var definitive bool
		if album, definitive = m.albumCoverRef(track); definitive && a.usable(album) {
			return album
		}
	}
	if ref, ok := m.libArtAhead(track); ok {
		return ref
	}
	station := m.stationArtRef(track) // ddsonic: radio_artwork_ddsonic.go
	for _, ref := range []artwork.Ref{album, station} {
		if a.usable(ref) {
			return ref
		}
	}
	return artwork.Ref{}
}

// libArtAhead is the first usable candidate ahead of a station's album
// cover for track: the image the station named for its song, the
// recording's identified artwork, the track's own, or a verified release's
// cover. ok is false when there is none.
func (m Model) libArtAhead(track playlist.Track) (artwork.Ref, bool) {
	a := m.lib.art
	if a == nil {
		return artwork.Ref{}, false
	}
	var recording, cover artwork.Ref
	if m.lib.enrich {
		cover = m.lookupCoverRef(track) // ddsonic: a verified release's cover, after the track's own
		if r := a.recording; r.Station != "" && r.Station == track.Path && r.Station == m.liveStationPlaying() && r.StreamTitle == m.streamTitle {
			recording = artwork.URLRef(r.URL)
		}
	}
	// ddsonic: the image the station named for its song first, with the
	// artwork setting alone (radio_artwork_ddsonic.go).
	refs := append([]artwork.Ref{m.broadcasterArtRef(track)}, artwork.Candidates(track, recording, artwork.Ref{})...)
	for _, ref := range append(refs, cover) {
		if a.usable(ref) {
			return ref, true
		}
	}
	return artwork.Ref{}, false
}

// usable reports whether ref is a candidate not known to have none and not
// failed since the view opened.
func (a *libArt) usable(ref artwork.Ref) bool {
	return !ref.IsZero() && !a.isMissing(ref.Key) && !slices.Contains(a.failed, ref.Key)
}

// liveStationPlaying is the Path of the live station playing now, as the
// info view's "Playing" line reads it, or "".
func (m Model) liveStationPlaying() string {
	playing, _ := m.currentPlaybackTrack()
	if m.player == nil || !m.player.IsPlaying() || !playing.IsLive() {
		return ""
	}
	return playing.Path
}

// artBox returns the cells an image of size fills beside the metadata in a
// body of width×rows, keeping its aspect with cells cellW×cellH pixels, or
// ok false when there is no room for it: the metadata keeps its column
// first, the artwork takes at most half the width.
func artBox(width, rows int, size image.Point, cellW, cellH int) (cols, artRows int, ok bool) {
	if size.X <= 0 || size.Y <= 0 {
		return 0, 0, false
	}
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 1, 2
	}
	maxCols := min(width-artIndent-artGap-artMetaMinWidth, width/2, kittyimg.MaxCells)
	artRows = min(rows, kittyimg.MaxCells)
	// cols/rows in cells, times cellW/cellH, is the image's width/height.
	cols = (artRows*size.X*cellH + size.Y*cellW - 1) / (size.Y * cellW)
	if cols > maxCols {
		cols = maxCols
		artRows = cols * size.Y * cellW / (size.X * cellH)
	}
	if artRows < artMinRows || cols < 1 {
		return 0, 0, false
	}
	return cols, artRows, true
}

// libInfoArtBox is the artwork's box in the info view as it is laid out
// now, or ok false when the view shows no artwork.
func (m Model) libInfoArtBox() (art *libArtImage, key string, cols, rows int, ok bool) {
	art, key = m.libInfoArt()
	if art == nil {
		return nil, "", 0, 0, false
	}
	width, bodyRows := m.bodySize()
	cols, rows, ok = artBox(width, bodyRows, art.img.Bounds().Size(), m.lib.art.cellW, m.lib.art.cellH)
	return art, key, cols, rows, ok
}

// libInfoBody renders the info view with the artwork beside the metadata,
// or ok false to leave it to cliamp's metadata-only view.
func (m Model) libInfoBody() (string, bool) {
	_, _, cols, artRows, ok := m.libInfoArtBox()
	if !ok {
		return "", false
	}
	width, rows := m.bodySize()
	art := kittyimg.Placeholders(m.lib.art.id, cols, artRows)
	pad := strings.Repeat(" ", cols)
	// infoLines' rows start with a two-cell indent of their own.
	metaWidth := width - artIndent - cols - artGap
	shown := m.infoWindow(metaWidth, rows, "…") // ddsonic: the Path fits the column (track_info_path_ddsonic.go)
	out := make([]string, rows)
	for i := range rows {
		left := pad
		if i < len(art) {
			left = art[i]
		}
		meta := ""
		if i < len(shown) {
			meta = ansi.Truncate(shown[i], metaWidth, "…")
		}
		out[i] = strings.Repeat(" ", artIndent) + left + strings.Repeat(" ", artGap) + meta
	}
	return bodyLines(out, rows), true
}

// libArtworkSync brings the terminal in line with the info view after msg:
// it sends the selected track's image once, places it anew when its box
// changes (a resize, the key bar, the cell size), asks for the cell size
// again after a resize (a font change moves it), and frees the image before
// ddsonic quits. It returns cmd with those sequences. Ticks and other
// messages that cannot change the box pass straight through.
func (m *Model) libArtworkSync(msg tea.Msg, cmd tea.Cmd) tea.Cmd {
	a := m.lib.art
	if a == nil {
		return cmd
	}
	if m.quitting {
		if a.sent == "" {
			return cmd
		}
		// sent stays set: a write still in flight may land after this
		// delete, so main frees the image again once the program has ended
		// (ArtworkCleanup).
		return tea.Sequence(tea.Raw(kittyimg.Delete(a.id)), cmd)
	}
	var out []tea.Cmd
	if c := m.stationFaviconCmd(); c != nil { // ddsonic: radio_artwork_ddsonic.go
		out = append(out, c)
	}
	selected := ""
	if m.showInfo {
		selected = m.libArtRef().Key
	}
	switch msg.(type) {
	case tea.WindowSizeMsg:
		if a.queried {
			out = append(out, tea.Raw(kittyimg.CellSizeQuery))
		}
	case tea.KeyPressMsg, uv.CellSizeEvent, artworkLoadedMsg, artworkWrittenMsg:
	default:
		// Ticks and the like change nothing, unless something replaced the
		// queue under the open view.
		if selected == a.selected {
			return tea.Batch(append(out, cmd)...)
		}
	}
	changed := selected != a.selected
	a.selected = selected
	if !m.showInfo {
		// A load that failed is tried again at the next open.
		a.failed = nil
		return tea.Batch(append(out, cmd)...) // the image stays with the terminal for the next open
	}
	if changed {
		// Artwork wanted anew under the open view loads. (A failed load is
		// not retried here, only at the next open; meanwhile the view falls
		// back to the next candidate.)
		out = append(out, m.libArtworkOpen())
	}
	// The update may have changed what the layout depends on (the info view
	// opening, the key bar); lay out as View will before measuring the box.
	m.recomputeLayout()
	art, key, cols, rows, ok := m.libInfoArtBox()
	var seq string
	switch {
	case !ok || a.writing: // a write in flight: its acknowledgement syncs again
	case a.sent != key:
		seq = art.send + kittyimg.Place(a.id, cols, rows)
		a.sent, a.cols, a.rows = key, cols, rows
	case a.cols != cols || a.rows != rows:
		seq = kittyimg.Place(a.id, cols, rows)
		a.cols, a.rows = cols, rows
	}
	if seq != "" {
		a.writing = true
		out = append(out, tea.Sequence(tea.Raw(seq), func() tea.Msg { return artworkWrittenMsg{} }))
	}
	return tea.Batch(append(out, cmd)...)
}

// libArtworkForgetRecording drops the identified recording's artwork as
// playback starts anew.
func (m *Model) libArtworkForgetRecording() {
	if a := m.lib.art; a != nil {
		a.recording = RecordingArtworkMsg{}
	}
}
