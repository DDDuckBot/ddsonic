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
//
// In this process a station keeps its l:N ID (Playlists) across these
// changes: a removed station's ID is refused rather than naming another
// station, and an added one gets a new N (keepLocalIDs). A restart numbers
// them in file order again, as before.

package radio

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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
	// ErrStationAmbiguous is a station whose name or url the app reads from
	// under a [table] header in radios.toml, after its own lines: which
	// bytes are the station's is unclear, so it is changed by hand.
	ErrStationAmbiguous = errors.New("this station shares its lines in radios.toml with another table; change it there by hand")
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
	p.stationsSave.Lock()
	defer p.stationsSave.Unlock()
	err = appendStation(path, station{name: name, url: rawURL}, func(stations []station) {
		p.setStations(stations, nil)
	})
	if err != nil {
		return playlist.Track{}, err
	}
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
// file's lock, and gives saved the file's stations as they are now, still
// under the lock, so overlapping saves update the provider in the file's
// order. A stream the file already has is ErrStationExists, and the file
// is left alone.
func appendStation(path string, s station, saved func([]station)) error {
	added, _, err := appendStations(path, []station{s}, nil, saved)
	if err == nil && added == 0 {
		return ErrStationExists
	}
	return err
}

// appendStations writes those of ss whose stream neither the file nor an
// earlier one of ss has, nor known reports, after radios.toml's current
// bytes, in one atomic replace under the file's lock, and gives saved the
// file's stations as they are then, as appendStation. It returns how many
// it wrote and how many it left out as duplicates. With none to write the
// file is left alone and saved is not called.
func appendStations(path string, ss []station, known func(url string) bool, saved func([]station)) (added, duplicate int, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, 0, fmt.Errorf("create radio stations directory: %w", err)
	}
	unlock, err := fileutil.LockFile(path + ".lock")
	if err != nil {
		return 0, 0, fmt.Errorf("lock radio stations: %w", err)
	}
	defer func() { _ = unlock() }()

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, 0, fmt.Errorf("read radio stations: %w", err)
	}
	stations, err := loadStations(path)
	if err != nil {
		return 0, 0, fmt.Errorf("read radio stations: %w", err)
	}
	have := make(map[string]bool, len(stations)+len(ss))
	for _, x := range stations {
		have[x.url] = true
	}
	var fresh []station
	for _, s := range ss {
		if have[s.url] || known != nil && known(s.url) {
			duplicate++
			continue
		}
		have[s.url] = true
		fresh = append(fresh, s)
	}
	if len(fresh) == 0 {
		return 0, duplicate, nil
	}
	var b strings.Builder
	b.Write(data)
	if len(data) > 0 {
		if data[len(data)-1] != '\n' {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	for i, s := range fresh {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[[station]]\nname = %q\nurl = %q\n", s.name, s.url)
	}
	if err := fileutil.WriteFileAtomic(path, []byte(b.String()), 0o644); err != nil {
		return 0, 0, fmt.Errorf("save radio stations: %w", err)
	}
	saved(append(stations, fresh...))
	return len(fresh), duplicate, nil
}

// RemoveStation removes the listener's station playing the stream at
// rawURL from radios.toml: its [[station]] section's own lines, and the
// blank lines that set it apart, so a station added and then removed leaves
// the file as it was. Every other byte stays. Hand-written sections that
// repeat the stream, listed once, go with it. A stream radios.toml no
// longer has is ErrStationGone, and the file is left alone.
//
// What is playing is not touched: a station removed while it plays plays
// on. As AddStation, it rereads the stations, tells the observer and waits
// for the disk.
func (p *Provider) RemoveStation(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	return p.rewriteStations(nil, func(data []byte, sections []stationSection) ([]byte, error) {
		var spans [][2]int
		for _, s := range sections {
			if s.url == rawURL {
				if s.ambiguous {
					return nil, ErrStationAmbiguous
				}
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
	err := p.rewriteStations(map[string]string{rawURL: newURL}, func(data []byte, sections []stationSection) ([]byte, error) {
		var edits []valueEdit
		for _, s := range sections {
			switch s.url {
			case rawURL:
				if s.ambiguous {
					return nil, ErrStationAmbiguous
				}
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
// the provider's stations are those of the new bytes, set under the file's
// lock, with the l:N IDs kept (renamed is the urls the change gives new
// ones), and the observer is told. An error from change leaves the file
// and the stations alone.
func (p *Provider) rewriteStations(renamed map[string]string, change func(data []byte, sections []stationSection) ([]byte, error)) error {
	dir, err := appdir.Dir()
	if err != nil {
		return fmt.Errorf("resolve radio stations directory: %w", err)
	}
	path := filepath.Join(dir, customStationsFile)
	p.stationsSave.Lock() // as the file's lock, also where that lock is not one
	defer p.stationsSave.Unlock()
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
	p.setStations(stations, renamed)
	p.favorites.toggled() // the observer resyncs all of radio's catalog
	return nil
}

// setStations makes stations, radios.toml's as it is now, the provider's,
// placed by keepLocalIDs.
func (p *Provider) setStations(stations []station, renamed map[string]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stations = keepLocalIDs(p.stations, stations, renamed)
}

// keepLocalIDs is next, the file's stations, placed after cur's built-in
// station so each station of cur keeps its index, the N of its l:N ID: one
// still in the file, by its url or the url renamed gives it, takes its
// place, and a removed one leaves a gone place. The file's other stations
// follow, in file order.
func keepLocalIDs(cur, next []station, renamed map[string]string) []station {
	unused := make(map[string][]int, len(next))
	for i, s := range next {
		unused[s.url] = append(unused[s.url], i)
	}
	placed := make([]bool, len(next))
	out := make([]station, 1, len(cur)+len(next))
	out[0] = cur[0]
	for _, s := range cur[1:] {
		url := s.url
		if to, ok := renamed[url]; ok {
			url = to
		}
		if q := unused[url]; !s.gone && len(q) > 0 {
			out = append(out, next[q[0]])
			placed[q[0]], unused[url] = true, q[1:]
			continue
		}
		out = append(out, station{gone: true})
	}
	for i, s := range next {
		if !placed[i] {
			out = append(out, s)
		}
	}
	return out
}
