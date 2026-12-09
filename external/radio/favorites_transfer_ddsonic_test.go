// ddsonic: tests for importing stations into Radio → Favorites and
// exporting its stations (favorites_transfer_ddsonic.go). All addresses
// are synthetic (example hosts, loopback).

package radio

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
)

func starred(urls ...string) *Favorites {
	f := &Favorites{byURL: map[string]struct{}{}}
	for _, u := range urls {
		f.stations = append(f.stations, CatalogStation{Name: "Starred " + u, URL: u})
		f.byURL[u] = struct{}{}
	}
	return f
}

func imported(entries ...[2]string) []playlist.Track {
	out := make([]playlist.Track, len(entries))
	for i, e := range entries {
		out[i] = playlist.Track{Title: e[0], Path: e[1]}
	}
	return out
}

// An import appends the new stations to radios.toml after its bytes as
// they were, in the file's order, as stations of the listener's own. A
// stream already in Favorites (one of the listener's stations or a
// starred one) or repeated in the import is a duplicate: the first one
// counts and the existing station keeps its name. An address that is not
// a direct http or https stream is invalid. A missing or unusable title
// is the stream's host.
func TestImportStationsAppendsNewStationsOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, "radios.toml")
	original := "# mine\n[[station]]\nname = \"Mine\"\nurl = \"http://127.0.0.1/mine\"\n"
	writeFile(t, path, original)
	p := New(Options{Favorites: starred("https://starred.example/live")})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })

	added, duplicate, invalid, err := p.ImportStations(imported(
		[2]string{"Renamed Mine", "http://127.0.0.1/mine"},
		[2]string{"Starred again", " https://starred.example/live "},
		[2]string{" New One ", "https://one.example/stream.mp3?type=.mp3"},
		[2]string{"New One twice", "https://one.example/stream.mp3?type=.mp3"},
		[2]string{"Not a stream", "ftp://files.example/x"},
		[2]string{"Local file", "/music/song.mp3"},
		[2]string{"", "http://untitled.example:8000/live"},
		[2]string{"Bad\x1btitle", "https://ctl.example/live"},
	))
	if err != nil {
		t.Fatal(err)
	}
	if added != 3 || duplicate != 3 || invalid != 2 {
		t.Errorf("added, duplicate, invalid = %d, %d, %d; want 3, 3, 2", added, duplicate, invalid)
	}
	if notified != 1 {
		t.Errorf("observer told %d times, want once", notified)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), original) {
		t.Errorf("radios.toml = %q, want it to start with the file as it was", data)
	}
	want := []string{
		"Mine http://127.0.0.1/mine",
		"New One https://one.example/stream.mp3?type=.mp3",
		"untitled.example http://untitled.example:8000/live",
		"ctl.example https://ctl.example/live",
	}
	if got := customTitles(p.CustomStationTracks()); !slices.Equal(got, want) {
		t.Errorf("custom stations = %v, want %v", got, want)
	}
	// Read back as a new process would.
	if got := customTitles(New(Options{Favorites: starred()}).CustomStationTracks()); !slices.Equal(got, want) {
		t.Errorf("custom stations reread = %v, want %v", got, want)
	}
}

// An import with nothing new leaves radios.toml alone: not rewritten, not
// even replaced with the same bytes, and nobody is told of a change.
func TestImportStationsWithNothingNewWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, "radios.toml")
	writeFile(t, path, "[[station]]\nname = \"Mine\"\nurl = \"http://127.0.0.1/mine\"\n")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	p := New(Options{Favorites: starred()})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })

	added, duplicate, invalid, err := p.ImportStations(imported(
		[2]string{"Mine", "http://127.0.0.1/mine"},
		[2]string{"Page", "not a url"},
	))
	if err != nil || added != 0 || duplicate != 1 || invalid != 1 {
		t.Fatalf("import = %d, %d, %d, %v; want 0, 1, 1, nil", added, duplicate, invalid, err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Error("radios.toml was rewritten, want it left alone")
	}
	if notified != 0 {
		t.Errorf("observer told %d times, want never", notified)
	}

	// An empty config folder stays without a radios.toml.
	empty := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", empty)
	if _, _, _, err := New(Options{Favorites: starred()}).ImportStations(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(empty, "radios.toml")); !os.IsNotExist(err) {
		t.Errorf("radios.toml after an empty import: %v, want none", err)
	}
}

// A save that fails adds nothing: radios.toml keeps its bytes, the
// listener's stations stay as they were and the error says so.
func TestImportStationsFailureAddsNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	// radios.toml is a link to a file in a directory nobody may write,
	// so the atomic replace cannot make its temporary file there.
	locked := t.TempDir()
	original := "[[station]]\nname = \"Mine\"\nurl = \"http://127.0.0.1/mine\"\n"
	writeFile(t, filepath.Join(locked, "radios.toml"), original)
	if err := os.Symlink(filepath.Join(locked, "radios.toml"), filepath.Join(dir, "radios.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	p := New(Options{Favorites: starred()})

	added, _, _, err := p.ImportStations(imported([2]string{"New", "https://new.example/live"}))
	if err == nil || added != 0 {
		t.Fatalf("import = %d added, %v; want 0 and an error", added, err)
	}
	if data, _ := os.ReadFile(filepath.Join(locked, "radios.toml")); string(data) != original {
		t.Errorf("radios.toml = %q, want it as it was", data)
	}
	if got := customTitles(p.CustomStationTracks()); !slices.Equal(got, []string{"Mine http://127.0.0.1/mine"}) {
		t.Errorf("custom stations = %v, want them as they were", got)
	}
}

func readExport(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// exportable is a list of stations as Favorites gives them, with
// credentials in their addresses and one address that is no stream.
func exportable() []playlist.Track {
	return imported(
		[2]string{"Plain", "https://plain.example/live?type=.mp3&bitrate=128"},
		[2]string{"With User", "https://listener:hunter2@user.example:8443/stream"},
		[2]string{"Tokens", "https://tok.example/s?access_token=AAA&station=7&api-key=BBB&X-Amz-Signature=CCC&sig=DDD#t=EEE"},
		[2]string{"Header", "https://hdr.example/s?h=Bearer%20FFF&listen=1"},
		[2]string{"Web token", "https://jwt.example/s?x=eyJhbGciOiJub25lIn0.eyJzdWIiOiJ4In0.sig&q=ok"},
		[2]string{"Line\nbreak", "http://127.0.0.1:8000/radio"},
		[2]string{"Not a stream", "file:///music/song.mp3"},
	)
}

// Exporting writes Favorites' stations, in the order given, as
// radios.toml-shaped TOML that the import (and radios.toml) reads back,
// or as an M3U playlist. Credentials in an address are left out of it:
// its user and password, and query fields that carry tokens, keys or
// signatures (by name, or a bearer or web token value); its other query
// fields stay, in their order. A station whose address is no direct
// stream is omitted. The counts say so, and never what was left out.
func TestExportStationsWritesWithoutCredentials(t *testing.T) {
	dir := t.TempDir()
	wantURLs := []string{
		"https://plain.example/live?type=.mp3&bitrate=128",
		"https://user.example:8443/stream",
		"https://tok.example/s?station=7",
		"https://hdr.example/s?listen=1",
		"https://jwt.example/s?q=ok",
		"http://127.0.0.1:8000/radio",
	}
	wantNames := []string{"Plain", "With User", "Tokens", "Header", "Web token", "Line break"}

	path := filepath.Join(dir, "favorites.toml")
	res, err := ExportStations(path, exportable())
	if err != nil {
		t.Fatal(err)
	}
	if res != (ExportResult{Written: 6, Redacted: 4, Omitted: 1}) {
		t.Errorf("result = %+v, want 6 written, 4 redacted, 1 omitted", res)
	}
	got := readExport(t, path)
	for _, secret := range []string{"listener", "hunter2", "AAA", "BBB", "CCC", "DDD", "EEE", "FFF", "eyJ", "/music/"} {
		if strings.Contains(got, secret) {
			t.Errorf("export has %q:\n%s", secret, got)
		}
	}
	// The export is a radios.toml: an import of it adds these stations.
	cfg := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", cfg)
	writeFile(t, filepath.Join(cfg, "radios.toml"), got)
	var want []string
	for i := range wantURLs {
		want = append(want, wantNames[i]+" "+wantURLs[i])
	}
	if titles := customTitles(New(Options{Favorites: starred()}).CustomStationTracks()); !slices.Equal(titles, want) {
		t.Errorf("export read as radios.toml = %v, want %v", titles, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("export mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}

	m3u := filepath.Join(dir, "favorites.m3u")
	if _, err := ExportStations(m3u, exportable()); err != nil {
		t.Fatal(err)
	}
	wantM3U := "#EXTM3U\n"
	for i := range wantURLs {
		wantM3U += "#EXTINF:-1," + wantNames[i] + "\n" + wantURLs[i] + "\n"
	}
	if got := readExport(t, m3u); got != wantM3U {
		t.Errorf("m3u export =\n%s\nwant\n%s", got, wantM3U)
	}
}

// An export never replaces a file: an existing one is refused and kept as
// it was. A name that is neither .toml nor .m3u/.m3u8, or a folder that is
// not there, writes nothing.
func TestExportStationsWritesOnlyANewFile(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "mine.m3u")
	writeFile(t, existing, "keep me\n")
	if _, err := ExportStations(existing, exportable()); err == nil {
		t.Error("export over an existing file succeeded, want it refused")
	}
	if got := readExport(t, existing); got != "keep me\n" {
		t.Errorf("existing file = %q, want it kept", got)
	}
	for _, path := range []string{filepath.Join(dir, "favorites.pls"), filepath.Join(dir, "favorites"), filepath.Join(dir, "missing", "favorites.toml")} {
		if _, err := ExportStations(path, exportable()); err == nil {
			t.Errorf("export to %s succeeded, want it refused", filepath.Base(path))
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("folder has %d entries, want only the existing file", len(entries))
	}
}

// Streaming signatures and Subsonic credentials are credentials too: an
// export leaves out Akamai (hdnts, hdnea, hdntl), Wowza (wmsAuthSign) and
// nginx secure_link (md5) tokens, a value that carries an hmac, and a
// Subsonic stream's user, password, token and salt. A field joined to
// another with the legacy ; separator is judged on its own, so a token
// cannot ride behind a safe field. An address whose path has a token
// segment cannot be made safe and is omitted. Known safe fields stay.
func TestExportStationsDropsStreamingAndSubsonicCredentials(t *testing.T) {
	stations := imported(
		[2]string{"Akamai", "https://ak.example/live.mp3?hdnts=exp%3D1~acl%3D%2F*~hmac%3DAK1&bitrate=128"},
		[2]string{"Akamai URL", "https://ak.example/live.aac?hdnea=AK2&type=.aac&hdntl=AK3"},
		[2]string{"Wowza", "https://wz.example/radio/stream?wmsAuthSign=WZ1&sid=1"},
		[2]string{"Secure link", "https://sl.example/stream?md5=SL1&expires=2000000000&station=7"},
		[2]string{"Hmac value", "https://hv.example/s?auth_param=exp%3D1~hmac%3DHV1&format=mp3"},
		[2]string{"Subsonic", "https://sub.example/rest/stream.view?u=listener&p=enc%3ASS1&v=1.16.1&c=ddsonic&id=42"},
		[2]string{"Subsonic token", "https://sub.example/rest/stream?u=listener&t=SS2&s=SS3&v=1.16.1&c=ddsonic&id=43&format=mp3"},
		[2]string{"Semicolon", "https://semi.example/s?a=1;token=SC1;b=2&type=.mp3"},
		[2]string{"Path token", "https://pt.example/hdnts=exp=1~hmac=PT1/live.mp3?bitrate=64"},
	)
	path := filepath.Join(t.TempDir(), "favorites.m3u")
	res, err := ExportStations(path, stations)
	if err != nil {
		t.Fatal(err)
	}
	if res != (ExportResult{Written: 8, Redacted: 8, Omitted: 1}) {
		t.Errorf("result = %+v, want 8 written, 8 redacted, 1 omitted", res)
	}
	got := readExport(t, path)
	for _, secret := range []string{"AK1", "AK2", "AK3", "WZ1", "SL1", "HV1", "SS1", "SS2", "SS3", "SC1", "PT1", "listener", "hmac"} {
		if strings.Contains(got, secret) {
			t.Errorf("export has %q", secret)
		}
	}
	for _, kept := range []string{
		"https://ak.example/live.mp3?bitrate=128\n",
		"https://ak.example/live.aac?type=.aac\n",
		"https://wz.example/radio/stream?sid=1\n",
		"https://sl.example/stream?expires=2000000000&station=7\n",
		"https://hv.example/s?format=mp3\n",
		"https://sub.example/rest/stream.view?v=1.16.1&c=ddsonic&id=42\n",
		"https://sub.example/rest/stream?v=1.16.1&c=ddsonic&id=43&format=mp3\n",
		"https://semi.example/s?a=1;b=2&type=.mp3\n",
	} {
		if !strings.Contains(got, kept) {
			t.Errorf("export lacks %q", kept)
		}
	}
	if strings.Contains(got, "pt.example") {
		t.Errorf("export has the station with a path token:\n%s", got)
	}
}

// A title that is not valid UTF-8, as older tools write Latin-1, is
// imported with its bad bytes replaced, so radios.toml stays valid TOML
// and is read back with the same name.
func TestImportStationsNormalizesInvalidUTF8Titles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	p := New(Options{Favorites: starred()})
	added, _, _, err := p.ImportStations(imported([2]string{"Caf\xe9 FM", "https://cafe.example/live"}))
	if err != nil || added != 1 {
		t.Fatalf("import = %d, %v; want 1 added", added, err)
	}
	data := readExport(t, filepath.Join(dir, "radios.toml"))
	if want := "name = \"Caf\uFFFD FM\"\n"; !strings.Contains(data, want) || strings.Contains(data, `\x`) {
		t.Errorf("radios.toml = %q, want %q and no \\x escape", data, want)
	}
	if got := customTitles(New(Options{Favorites: starred()}).CustomStationTracks()); !slices.Equal(got, []string{"Caf\uFFFD FM https://cafe.example/live"}) {
		t.Errorf("reread = %v", got)
	}
}
