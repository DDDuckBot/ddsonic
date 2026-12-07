// ddsonic: the listener's own stations, the ones radios.toml lists, for
// Radio → Favorites, and adding one from ddsonic. Kept in its own file so
// upstream merges of provider.go stay conflict-free.
//
// Adding a station appends a [[station]] section to radios.toml, which
// stays the one file of the listener's stations, readable by every version
// that reads it: the file's bytes as they are on disk then, comments and
// hand edits included, are kept as they are and the section is written
// after them, all in one atomic replace. Nothing is removed or rewritten.
//
// Editing a station rewrites only the values of its name and url lines,
// and removing one takes out only its own lines (station_sections.go);
// every other byte stays, under the same lock and atomic replace.

package radio

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/tomlutil"
	"github.com/bjarneo/cliamp/internal/ytretired"
	"github.com/bjarneo/cliamp/playlist"
)

const customStationsFile = "radios.toml"

// Why AddStation refused a station.
var (
	ErrStationName   = errors.New("a station needs a name on one line")
	ErrStationURL    = errors.New("a station needs a direct http or https stream address")
	ErrStationExists = errors.New("this stream is already one of your stations")
	// ErrStationGone is a station to edit or remove that radios.toml no
	// longer has, edited away by hand or by another ddsonic.
	ErrStationGone = errors.New("this station is no longer in radios.toml")
)

// CustomStationTracks returns radios.toml's stations as playable tracks, in
// file order: LocalStationTracks without its first, the built-in cliamp
// radio listing, whose channels Browse Stations lists.
func (p *Provider) CustomStationTracks() []playlist.Track {
	local := p.LocalStationTracks()
	if len(local) == 0 {
		return nil
	}
	return local[1:]
}

// AddStation adds a station of the listener's own, named name, playing the
// stream at rawURL, to radios.toml, and returns it as a playable track.
// Both are trimmed. The name must be a single line; the address must be an
// http or https URL with a host and no spaces, and not a page ddsonic
// retired (ytretired, pageretired). Nothing fetches it: whether it plays
// is learned by playing it. A stream radios.toml already has is refused
// with ErrStationExists.
//
// The provider's stations are then reread from the file, so a hand edit
// made since start is listed too, and the favorites observer is told, as
// for a toggle, so the catalog (search) follows. It waits for the disk and
// for another ddsonic adding a station: call it off the UI goroutine.
func (p *Provider) AddStation(name, rawURL string) (playlist.Track, error) {
	name, rawURL = strings.TrimSpace(name), strings.TrimSpace(rawURL)
	if err := checkStationName(name); err != nil {
		return playlist.Track{}, err
	}
	if err := CheckStationURL(rawURL); err != nil {
		return playlist.Track{}, err
	}
	dir, err := appdir.Dir()
	if err != nil {
		return playlist.Track{}, fmt.Errorf("resolve radio stations directory: %w", err)
	}
	path := filepath.Join(dir, customStationsFile)
	stations, err := appendStation(path, station{name: name, url: rawURL})
	if err != nil {
		return playlist.Track{}, err
	}
	p.mu.Lock()
	p.stations = append(p.stations[:1:1], stations...)
	p.mu.Unlock()
	p.favorites.toggled() // the observer resyncs all of radio's catalog
	return playlist.Track{Path: rawURL, Title: name, Stream: true, Realtime: true}, nil
}

func checkStationName(name string) error {
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
		return ErrStationName
	}
	return nil
}

// CheckStationURL reports whether AddStation would take rawURL as a
// station's address, trimmed, before anything is saved: nil, or an error
// that is ErrStationURL.
func CheckStationURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || strings.ContainsFunc(rawURL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return ErrStationURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return ErrStationURL
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return ErrStationURL
	}
	if ytretired.Is(rawURL) {
		return fmt.Errorf("%w: %w", ErrStationURL, ytretired.Refuse(rawURL))
	}
	if pageretired.Is(rawURL) {
		return fmt.Errorf("%w: %w", ErrStationURL, pageretired.Refuse(rawURL))
	}
	return nil
}

// appendStation writes s after radios.toml's current bytes, under the
// file's lock, and returns the file's stations as they are now. A stream
// the file already has is ErrStationExists, and the file is left alone.
func appendStation(path string, s station) ([]station, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create radio stations directory: %w", err)
	}
	unlock, err := fileutil.LockFile(path + ".lock")
	if err != nil {
		return nil, fmt.Errorf("lock radio stations: %w", err)
	}
	defer func() { _ = unlock() }()

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read radio stations: %w", err)
	}
	stations, err := loadStations(path)
	if err != nil {
		return nil, fmt.Errorf("read radio stations: %w", err)
	}
	if slices.ContainsFunc(stations, func(x station) bool { return x.url == s.url }) {
		return nil, ErrStationExists
	}
	var b strings.Builder
	b.Write(data)
	if len(data) > 0 {
		if data[len(data)-1] != '\n' {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "[[station]]\nname = %q\nurl = %q\n", s.name, s.url)
	if err := fileutil.WriteFileAtomic(path, []byte(b.String()), 0o644); err != nil {
		return nil, fmt.Errorf("save radio stations: %w", err)
	}
	return append(stations, s), nil
}

// RemoveStation removes the listener's station playing the stream at
// rawURL from radios.toml: its [[station]] section's own lines, and one
// blank line that set it apart, so a station added and then removed leaves
// the file as it was. Every other byte stays. Hand-written sections that
// repeat the stream, listed once, go with it. A stream radios.toml no
// longer has is ErrStationGone, and the file is left alone.
//
// What is playing is not touched: a station removed while it plays plays
// on. As AddStation, it rereads the stations, tells the observer and waits
// for the disk.
func (p *Provider) RemoveStation(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	return p.rewriteStations(func(data []byte, sections []stationSection) ([]byte, error) {
		var spans [][2]int
		for _, s := range sections {
			if s.url == rawURL {
				spans = append(spans, s.removal(data))
			}
		}
		if len(spans) == 0 {
			return nil, ErrStationGone
		}
		return cutSpans(data, spans), nil
	})
}

// EditStation gives the listener's station playing the stream at rawURL
// the name name and the stream at newURL, checked as AddStation checks
// them, and returns it as a playable track. Only the values of its name
// and url lines change; every other byte of radios.toml stays.
// Hand-written sections that repeat the stream, listed once, change with
// it. A newURL another of the listener's stations has is ErrStationExists;
// a rawURL radios.toml no longer has is ErrStationGone.
//
// What is playing is not touched: a station edited while it plays plays
// on, from the stream it started. As AddStation, it rereads the stations,
// tells the observer and waits for the disk.
func (p *Provider) EditStation(rawURL, name, newURL string) (playlist.Track, error) {
	rawURL = strings.TrimSpace(rawURL)
	name, newURL = strings.TrimSpace(name), strings.TrimSpace(newURL)
	if err := checkStationName(name); err != nil {
		return playlist.Track{}, err
	}
	if err := CheckStationURL(newURL); err != nil {
		return playlist.Track{}, err
	}
	err := p.rewriteStations(func(data []byte, sections []stationSection) ([]byte, error) {
		var edits []valueEdit
		for _, s := range sections {
			switch s.url {
			case rawURL:
				edits = append(edits, valueEdit{s.nameValue, name}, valueEdit{s.urlValue, newURL})
			case newURL:
				return nil, ErrStationExists
			}
		}
		if len(edits) == 0 {
			return nil, ErrStationGone
		}
		return replaceValues(data, edits), nil
	})
	if err != nil {
		return playlist.Track{}, err
	}
	return playlist.Track{Path: newURL, Title: name, Stream: true, Realtime: true}, nil
}

// rewriteStations replaces radios.toml with what change makes of its
// bytes and stations, under the file's lock, in one atomic replace; then
// the provider's stations are those of the new bytes and the observer is
// told. An error from change leaves the file and the stations alone.
func (p *Provider) rewriteStations(change func(data []byte, sections []stationSection) ([]byte, error)) error {
	dir, err := appdir.Dir()
	if err != nil {
		return fmt.Errorf("resolve radio stations directory: %w", err)
	}
	path := filepath.Join(dir, customStationsFile)
	unlock, err := fileutil.LockFile(path + ".lock")
	if err != nil {
		return fmt.Errorf("lock radio stations: %w", err)
	}
	defer func() { _ = unlock() }()

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read radio stations: %w", err)
	}
	updated, err := change(data, stationSections(data))
	if err != nil {
		return err
	}
	if err := fileutil.WriteFileAtomic(path, updated, 0o644); err != nil {
		return fmt.Errorf("save radio stations: %w", err)
	}
	var stations []station
	tomlutil.ParseSections(updated, "station", func(f map[string]string) { // as loadStations
		if s := (station{name: f["name"], url: f["url"]}); s.name != "" && s.url != "" {
			stations = append(stations, s)
		}
	})
	p.mu.Lock()
	p.stations = append(p.stations[:1:1], stations...)
	p.mu.Unlock()
	p.favorites.toggled() // the observer resyncs all of radio's catalog
	return nil
}
