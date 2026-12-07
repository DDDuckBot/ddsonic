// ddsonic: importing stations into Radio → Favorites from a file the
// listener picks, and exporting Favorites' stations to one. Kept in its
// own file so upstream merges of provider.go stay conflict-free.
//
// An import adds stations of the listener's own, as a does
// (custom_stations.go): one atomic append to radios.toml for the whole
// file, after its bytes as they are, and no write at all when nothing is
// new. A station's identity is its stream address, as everywhere in
// Favorites: one Favorites already lists, starred or the listener's own,
// is a duplicate and keeps its name. Nothing is fetched.
//
// An export writes a new file, never over one, of the stations Favorites
// lists, as radios.toml-shaped TOML or as M3U. Credentials an address
// carries are left out of it (exportURL).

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
	"github.com/bjarneo/cliamp/playlist"
)

// ImportStations adds stations, each a Title and a stream Path, as
// stations of the listener's own, in the given order, and reports how
// many it added, how many Favorites already had (or an earlier one of
// stations repeated) and how many it left out as invalid. Each is checked
// as AddStation checks it, its address trimmed; a title that is empty or
// not one line is the address's host. Either all the new ones are saved,
// or, with an error, none.
//
// As AddStation it rereads the stations, tells the observer when it added
// any, and waits for the disk: call it off the UI goroutine.
func (p *Provider) ImportStations(stations []playlist.Track) (added, duplicate, invalid int, err error) {
	var valid []station
	for _, t := range stations {
		s, ok := importedStation(t)
		if !ok {
			invalid++
			continue
		}
		valid = append(valid, s)
	}
	if len(valid) == 0 {
		return 0, 0, invalid, nil
	}
	dir, err := appdir.Dir()
	if err != nil {
		return 0, 0, 0, fmt.Errorf("resolve radio stations directory: %w", err)
	}
	p.stationsSave.Lock()
	defer p.stationsSave.Unlock()
	added, duplicate, err = appendStations(filepath.Join(dir, customStationsFile), valid, p.favorites.Contains, func(stations []station) {
		p.setStations(stations, nil)
	})
	if err != nil {
		return 0, 0, 0, err
	}
	if added > 0 {
		p.favorites.toggled() // the observer resyncs all of radio's catalog
	}
	return added, duplicate, invalid, nil
}

// importedStation is t as a station of the listener's own, or false when
// its address is not one AddStation takes.
func importedStation(t playlist.Track) (station, bool) {
	rawURL := strings.TrimSpace(t.Path)
	if CheckStationURL(rawURL) != nil {
		return station{}, false
	}
	// Bad bytes (a Latin-1 title, say) become U+FFFD, so radios.toml's
	// quoted name stays valid TOML.
	name := strings.TrimSpace(strings.ToValidUTF8(t.Title, "\uFFFD"))
	if checkStationName(name) != nil {
		u, _ := url.Parse(rawURL) // CheckStationURL parsed it
		name = u.Hostname()
	}
	return station{name: name, url: rawURL}, true
}

// Why ExportStations wrote nothing.
var (
	ErrExportFormat = errors.New("export to a .toml or .m3u file")
	ErrExportExists = errors.New("that file already exists; choose a new name")
)

// ExportResult is what an export wrote: Written stations, of which
// Redacted had credentials left out of their address, and Omitted
// stations left out because their address is no direct stream.
type ExportResult struct {
	Written, Redacted, Omitted int
}

// ExportStations writes stations, each a Title and a stream Path, in the
// given order, to a new file at path: radios.toml-shaped TOML when its
// name ends in .toml, M3U when in .m3u or .m3u8. An existing file is
// ErrExportExists and is left as it is; the folder must exist. The file is
// readable by its owner alone. A failed write leaves no file behind.
func ExportStations(path string, stations []playlist.Track) (ExportResult, error) {
	var res ExportResult
	format := strings.ToLower(filepath.Ext(path))
	switch format {
	case ".toml", ".m3u", ".m3u8":
	default:
		return res, ErrExportFormat
	}
	var b strings.Builder
	if format != ".toml" {
		b.WriteString("#EXTM3U\n")
	}
	for _, t := range stations {
		u, redacted, safe := exportURL(strings.TrimSpace(t.Path))
		if !safe || CheckStationURL(u) != nil {
			res.Omitted++
			continue
		}
		if redacted {
			res.Redacted++
		}
		name := exportName(t.Title, u)
		if format == ".toml" {
			if res.Written > 0 {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "[[station]]\nname = %q\nurl = %q\n", name, u)
		} else {
			fmt.Fprintf(&b, "#EXTINF:-1,%s\n%s\n", name, u)
		}
		res.Written++
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return ExportResult{}, ErrExportExists
	}
	if err != nil {
		return ExportResult{}, fmt.Errorf("create export: %w", err)
	}
	_, err = f.WriteString(b.String())
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return ExportResult{}, fmt.Errorf("write export: %w", err)
	}
	return res, nil
}

// exportName is a station's name for an export: one line, its control
// characters spaces, or the address's host when nothing is left.
func exportName(title, rawURL string) string {
	name := strings.Join(strings.FieldsFunc(strings.ToValidUTF8(title, " "), func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}), " ")
	if name == "" {
		if u, err := url.Parse(rawURL); err == nil {
			name = u.Hostname()
		}
	}
	return name
}

// exportURL is rawURL without the credentials it carries, whether it had
// any, and false when it cannot be made safe: a path segment shaped
// name=value whose name is a credential's (an Akamai path token, say).
// Left out are its user and password, its fragment, and each query field
// that carries a credential (credentialField), and a Subsonic stream's
// user, password, token and salt. Fields joined by the legacy ; separator
// are judged one by one. The other fields stay as they are written, in
// their order. An address that does not parse is returned as it is, for
// the caller to omit.
func exportURL(rawURL string) (string, bool, bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL, false, true
	}
	for _, segment := range strings.Split(u.EscapedPath(), "/") {
		if key, value, ok := strings.Cut(segment, "="); ok && credentialField(unescapeQuery(key), unescapeQuery(value)) {
			return "", true, false
		}
	}
	redacted := u.User != nil || u.Fragment != "" || u.RawFragment != ""
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	if u.RawQuery != "" {
		subsonic := subsonicAuth(u)
		var kept []string
		for _, field := range strings.Split(u.RawQuery, "&") {
			var parts []string
			for _, part := range strings.Split(field, ";") {
				key, value, _ := strings.Cut(part, "=")
				key = unescapeQuery(key)
				if credentialField(key, unescapeQuery(value)) || subsonic && subsonicField(key) {
					redacted = true
					continue
				}
				parts = append(parts, part)
			}
			if len(parts) > 0 {
				kept = append(kept, strings.Join(parts, ";"))
			}
		}
		u.RawQuery = strings.Join(kept, "&")
		u.ForceQuery = false
	}
	return u.String(), redacted, true
}

// subsonicAuth reports whether u is a Subsonic API address (Subsonic,
// Navidrome and the like) that signs in by its query: a /rest/ path, or a
// u field with a p or t field beside it.
func subsonicAuth(u *url.URL) bool {
	q, _ := url.ParseQuery(strings.ReplaceAll(u.RawQuery, ";", "&"))
	_, user := q["u"]
	_, pass := q["p"]
	_, token := q["t"]
	return strings.Contains(u.Path, "/rest/") || user && (pass || token)
}

// subsonicField reports whether key is one of a Subsonic sign-in's fields:
// user, password, token and salt.
func subsonicField(key string) bool {
	switch key {
	case "u", "p", "t", "s":
		return true
	}
	return false
}

func unescapeQuery(s string) string {
	if v, err := url.QueryUnescape(s); err == nil {
		return v
	}
	return s
}

// Query field names, lower case without - _ or ., that carry credentials:
// credentialNames as they are, and any that has a credentialPart.
var (
	credentialNames = map[string]bool{
		"key": true, "sig": true, "auth": true, "pass": true, "pwd": true,
		"passwd": true, "jwt": true, "bearer": true, "session": true,
		"hmac": true, "authorization": true, "oauth": true, "md5": true,
		"hdnts": true, "hdnea": true, "hdntl": true,
	}
	credentialParts = []string{
		"token", "secret", "password", "signature", "apikey", "accesskey",
		"credential", "privatekey", "sessionid", "authkey", "authsign", "xamz", "xgoog",
	}
)

// credentialField reports whether a query field, its name and value
// unescaped, carries a credential.
func credentialField(key, value string) bool {
	name := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' {
			return -1
		}
		return unicode.ToLower(r)
	}, key)
	if credentialNames[name] {
		return true
	}
	for _, part := range credentialParts {
		if strings.Contains(name, part) {
			return true
		}
	}
	v := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(v, "bearer ") || strings.HasPrefix(v, "basic ") || strings.Contains(v, "hmac=") {
		return true
	}
	// A web token: three dot-separated parts, the first a base64 JSON header.
	return strings.HasPrefix(value, "eyJ") && strings.Count(value, ".") == 2
}
