package model

// ddsonic: Station Details and contextual Surprise Me in the radio station
// lists (#297), driven through the library's own keys.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// stationsRadio is a radio directory whose Trending Stations are stations.
type stationsRadio struct {
	orderRadio
	stations []playlist.Track
}

func (r *stationsRadio) TrendingStations() ([]provider.RankedTrack, error) {
	return unvoted(r.stations...), nil
}
func (r *stationsRadio) SurpriseStation() ([]playlist.Track, error) { return nil, nil }

// detailedStation is a directory station as the radio provider lists it,
// with every field the directory gave.
func detailedStation() playlist.Track {
	url := "https://uno.example/live"
	return playlist.Track{Path: url, Title: "Radio Uno", Genre: "jazz,swing", Stream: true, Realtime: true,
		ProviderMeta: map[string]string{
			"radio.name": "Radio Uno", "radio.url": url, "radio.country": "France",
			"radio.state": "Île-de-France", "radio.codec": "MP3", "radio.bitrate": "128",
			"radio.homepage": "https://uno.example",
		}}
}

// openTrending opens Radio → Discover → Trending Stations on stations.
func openTrending(t *testing.T, stations ...playlist.Track) Model {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetRadioFavorites(radio.LoadFavorites())
	m.SetLibrary(library.Root(library.Sources{Radio: &stationsRadio{stations: stations}}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Discover", "Trending Stations"} {
		m = libEnter(t, m, title)
	}
	return m
}

// keyHint is the key bar's hint for key, or "" when the bar has none.
func keyHint(m Model, key string) string {
	v := m.libraryKeyView()
	for _, r := range slices.Concat(v.own, v.pass) {
		if slices.Contains(r.keys, key) {
			return r.label
		}
	}
	return ""
}

// i on a station row shows its details, as the directory gave them, and
// plays nothing. Esc goes back to the list where it was. The queue's i is
// still Track Info.
func TestStationDetails(t *testing.T) {
	m := openTrending(t, discoverStation("bare"), detailedStation())
	libSelect(t, &m, "Radio Uno")
	if got := keyHint(m, "i"); got != "Details" {
		t.Errorf("i on a station = %q, want Details", got)
	}
	m = libPress(t, m, "i")
	if m.activeScreen() != screenInfo {
		t.Fatalf("i opened screen %v, want the details", m.activeScreen())
	}
	wantInView(t, viewText(m), []string{
		"Station Details", "Title: Radio Uno", "Tags: jazz,swing", "Country: France",
		"Region: Île-de-France", "Reported codec: MP3", "Reported bitrate: 128 kbps",
		"Homepage: https://uno.example", "Type: Live radio",
	}, []string{"Track Info", "  Codec:", "  Bitrate:", "Detected", "Verified", "Bit-perfect", "Hz"})
	if m.playlist.Len() != 0 {
		t.Fatalf("details queued %d tracks", m.playlist.Len())
	}
	m = libPress(t, m, "esc")
	if f := m.libTop(); m.activeScreen() != screenLibrary || f.entries[f.cursor].Title != "Radio Uno" {
		t.Fatalf("back on screen %v row %d, want the list on Radio Uno", m.activeScreen(), f.cursor)
	}

	// A station the directory told little about shows what there is.
	libSelect(t, &m, "bare")
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Station Details", "Title: bare", "Type: Live radio"},
		[]string{"Country:", "Region:", "codec:", "Codec:", "bitrate:", "Bitrate:", "Homepage:", "Tags:"})
	m = libPress(t, m, "i") // i closes, as in Track Info

	// The queue's i still shows the queued track's Track Info.
	m = libPress(t, m, "enter")
	m = libPress(t, m, "tab")
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Track Info", "Title: bare"}, []string{"Station Details"})
}

// Rows that are not stations have no details.
func TestStationDetailsOnlyOnStations(t *testing.T) {
	m := openTrending(t, detailedStation())
	m = libPress(t, m, "esc") // Discover's menu
	if got := keyHint(m, "i"); got != "" {
		t.Errorf("i on a menu row = %q, want none", got)
	}
	m = libPress(t, m, "i")
	if m.activeScreen() != screenLibrary {
		t.Errorf("i on a menu row opened screen %v", m.activeScreen())
	}
}

// z in a station list picks one of its stations at random and selects it,
// always another than the one selected, and plays nothing.
func TestContextualSurpriseMe(t *testing.T) {
	m := openTrending(t, discoverStation("alpha"), discoverStation("bravo"), discoverStation("charlie"))
	if got := keyHint(m, "z"); got != "Surprise me" {
		t.Errorf("z in a station list = %q, want Surprise me", got)
	}
	seen := map[string]bool{}
	for range 60 {
		before := m.libTop().cursor
		m = libPress(t, m, "z")
		f := m.libTop()
		if f.cursor == before {
			t.Fatalf("z stayed on %q", f.entries[before].Title)
		}
		seen[f.entries[f.cursor].Title] = true
	}
	if len(seen) != 3 {
		t.Errorf("z picked %d of the 3 stations: %v", len(seen), seen)
	}
	if m.playlist.Len() != 0 || m.activeScreen() != screenLibrary {
		t.Fatalf("z queued %d tracks, screen %v", m.playlist.Len(), m.activeScreen())
	}
	// Enter plays the station picked, as on any row.
	picked := m.libTop().entries[m.libTop().cursor].Title
	m = libPress(t, m, "enter")
	if tr, _ := m.playlist.Track(m.playlist.Index()); tr.Title != picked {
		t.Errorf("Enter played %q, want %q", tr.Title, picked)
	}
}

// Without another station to pick, z is not offered and does nothing.
func TestContextualSurpriseMeNeedsStations(t *testing.T) {
	m := openTrending(t, discoverStation("alone"))
	if got := keyHint(m, "z"); got != "" {
		t.Errorf("z with one station = %q, want none", got)
	}
	m = libPress(t, m, "esc") // Discover's menu
	if got := keyHint(m, "z"); got != "" {
		t.Errorf("z on a menu = %q, want none", got)
	}
	m = libPress(t, m, "z")
	if f := m.libTop(); f.entries[f.cursor].Title != "Trending Stations" {
		t.Errorf("z on a menu moved to %q", f.entries[f.cursor].Title)
	}
}

// Sounds are Realtime like a station but are no station: in Generated
// Noise and Ambient Sounds, i and z are not offered and do nothing.
func TestStationKeysNotInSounds(t *testing.T) {
	for _, list := range []string{"Generated Noise", "Ambient Sounds"} {
		t.Run(list, func(t *testing.T) {
			m := newLibraryModel(library.Root(library.Sources{Sounds: true, AmbientSounds: ambient.Recordings}))
			m = resized(t, m, 120, 40)
			m = libEnter(t, m, "Sounds")
			m = libEnter(t, m, list)
			if len(m.libTop().entries) < 2 {
				t.Fatalf("%s has %d rows, want several", list, len(m.libTop().entries))
			}
			for _, key := range []string{"i", "z"} {
				if got := keyHint(m, key); got != "" {
					t.Errorf("%s on a sound = %q, want none", key, got)
				}
			}
			before := m.libTop().cursor
			m = libPress(t, m, "z")
			m = libPress(t, m, "i")
			if m.activeScreen() != screenLibrary || m.libTop().cursor != before || m.playlist.Len() != 0 {
				t.Errorf("i, z on a sound: screen %v, cursor %d (was %d), %d queued",
					m.activeScreen(), m.libTop().cursor, before, m.playlist.Len())
			}
		})
	}
}

// Station Details is text only: opening it asks for no artwork, even for a
// station that carries an artwork URL (a searched station can), and draws
// none. The queue's Track Info on the same station still loads it.
func TestStationDetailsRequestsNoArtwork(t *testing.T) {
	station := detailedStation()
	station.AlbumArtURL = "https://art.example/uno.png"
	m := openTrending(t, station, discoverStation("bare"))
	f := &fakeArt{have: map[string]bool{station.AlbumArtURL: true}}
	m.SetArtwork(f.load)
	libSelect(t, &m, "Radio Uno")
	updated, cmd := m.Update(libKey("i"))
	m = updated.(Model)
	msgs := msgsOf(cmd)
	if m.activeScreen() != screenInfo || f.calls != 0 || len(msgs) != 0 || hasArt(m) {
		t.Fatalf("Station Details: screen %v, %d artwork loads, %d messages, art %v; want text only",
			m.activeScreen(), f.calls, len(msgs), hasArt(m))
	}
	wantInView(t, viewText(m), []string{"Station Details", "Title: Radio Uno"}, nil)

	// Track Info in the queue keeps its artwork.
	m = libPress(t, m, "i")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "tab")
	m, _ = press(t, m, "i")
	if f.calls != 1 || !hasArt(m) {
		t.Fatalf("Track Info: %d artwork loads, art %v; want its artwork", f.calls, hasArt(m))
	}
	wantInView(t, viewText(m), []string{"Track Info"}, []string{"Station Details"})

	// Its artwork now loaded, Station Details still draws none.
	m, _ = press(t, m, "esc")
	m = libPress(t, m, "tab")
	libSelect(t, &m, "Radio Uno")
	m = libPress(t, m, "i")
	if m.activeScreen() != screenInfo || hasArt(m) || f.calls != 1 {
		t.Errorf("Station Details again: screen %v, art %v, %d loads; want text only", m.activeScreen(), hasArt(m), f.calls)
	}
}

// Favorites holds directory stations and favorite channels: i shows a
// starred station's details, z picks among its stations only. A channel
// favorite queues songs and is no station.
func TestStationKeysInFavorites(t *testing.T) {
	m, fx := newFavModel(t)
	m = resized(t, m, 120, 40)
	for _, s := range []radio.CatalogStation{fx.uno, fx.dos} {
		if _, err := fx.favs.Toggle(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fx.chans.Toggle(radio.ChannelFavorite{ID: "lofi", Name: "Lofi channel"}); err != nil {
		t.Fatal(err)
	}
	m = libEnter(t, m, "Radio")
	m = libEnter(t, m, "Favorites")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Lofi channel", "Radio Dos", "Radio Uno"}) {
		t.Fatalf("Favorites = %v, want the channel and the two stations", got)
	}

	libSelect(t, &m, "Lofi channel")
	if got := keyHint(m, "i"); got != "" {
		t.Errorf("i on a channel favorite = %q, want none", got)
	}
	m = libPress(t, m, "i")
	if m.activeScreen() != screenLibrary {
		t.Fatalf("i on a channel favorite opened screen %v", m.activeScreen())
	}
	// From the channel, z can pick either station, and only those.
	if got := keyHint(m, "z"); got != "Surprise me" {
		t.Errorf("z in Favorites = %q, want Surprise me", got)
	}
	for range 30 {
		libSelect(t, &m, "Lofi channel")
		m = libPress(t, m, "z")
		if f := m.libTop(); !libIsStation(f.entries[f.cursor]) {
			t.Fatalf("z picked %q, no station", f.entries[f.cursor].Title)
		}
	}

	libSelect(t, &m, "Radio Uno")
	if got := keyHint(m, "i"); got != "Details" {
		t.Errorf("i on a starred station = %q, want Details", got)
	}
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Station Details", "Title: Radio Uno", "Country: Chile", "Reported codec: MP3"}, nil)
	if m.playlist.Len() != 0 {
		t.Errorf("details queued %d tracks", m.playlist.Len())
	}
}

// In a list of streams, i and z take the live stations (a directory
// station, a channel stream, radios.toml's) and leave a song over HTTP and
// a file alone. A searched station has details too.
func TestStationKeysOnlyOnLiveStations(t *testing.T) {
	m, _ := newFavModel(t)
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Mixed")
	for title, want := range map[string]string{
		"Radio Uno [Chile · MP3 128k]": "Details", "Groove": "Details", "cliamp radio": "Details",
		"A song": "", "A file": "",
	} {
		libSelect(t, &m, title)
		if got := keyHint(m, "i"); got != want {
			t.Errorf("i on %q = %q, want %q", title, got, want)
		}
	}
	for range 40 {
		m = libPress(t, m, "z")
		if f := m.libTop(); !libIsStation(f.entries[f.cursor]) {
			t.Fatalf("z picked %q, no station", f.entries[f.cursor].Title)
		}
	}

	m = libPress(t, m, "esc")
	m = libEnter(t, m, "Search")
	m = libPress(t, typeText(t, m, "uno"), "enter")
	libSelect(t, &m, "Search the radio directory")
	if got := keyHint(m, "i"); got != "" {
		t.Errorf("i on a search row = %q, want none", got)
	}
	libSelect(t, &m, "Radio Uno")
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Station Details", "Title: Radio Uno"}, nil)
}

// A list that is loading or failed offers neither key, and they do nothing
// to the rows it still shows.
func TestStationKeysWaitForTheList(t *testing.T) {
	for name, hold := range map[string]func(*libFrame){
		"loading": func(f *libFrame) { f.cancel = func() {} },
		"failed":  func(f *libFrame) { f.err = context.DeadlineExceeded },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := newFavModel(t)
			m = resized(t, m, 120, 40)
			m = libEnter(t, m, "Chile")
			hold(m.libTop())
			for _, key := range []string{"i", "z"} {
				if got := keyHint(m, key); got != "" {
					t.Errorf("%s on a %s list = %q, want none", key, name, got)
				}
			}
			m = libPress(t, m, "z")
			m = libPress(t, m, "i")
			if m.activeScreen() != screenLibrary || m.libTop().cursor != 0 {
				t.Errorf("i, z on a %s list: screen %v, cursor %d", name, m.activeScreen(), m.libTop().cursor)
			}
		})
	}
}

// In the library, the info view has no Ctrl+I (#37): a distinguished Ctrl+I
// and Tab, which is what most terminals send for Ctrl+I, both leave Station
// Details and Track Info as they are and save nothing. The key bar offers no
// Ctrl+I, and Esc and i still close. A saved Metadata preference is kept.
func TestInfoViewIgnoresCtrlIInLibrary(t *testing.T) {
	m := openTrending(t, detailedStation())
	saver := &recordingConfigSaver{}
	m.configSaver = saver
	m.showMetadata = true

	stays := func(m Model, title string) {
		t.Helper()
		for _, key := range []string{"ctrl+i", "tab"} {
			m = queuePress(m, key)
			if m.activeScreen() != screenInfo {
				t.Fatalf("%s in %s: screen %v, want it to stay open", key, title, m.activeScreen())
			}
			// Track Info's muted metadata_enrichment hint is not the key bar's
			// "Ctrl+I Metadata"; any other "Metadata" still fails.
			view := strings.ReplaceAll(viewText(m), enrichHint, "")
			wantInView(t, view, []string{title}, []string{"Ctrl+I", "Metadata"})
		}
		if len(saver.values) != 0 || !m.showMetadata {
			t.Fatalf("in %s: saved %v, metadata %v; want nothing saved and the preference kept", title, saver.values, m.showMetadata)
		}
	}

	libSelect(t, &m, "Radio Uno")
	m = libPress(t, m, "i")
	stays(m, "Station Details")
	if m = libPress(t, m, "esc"); m.activeScreen() != screenLibrary {
		t.Fatalf("esc from Station Details: screen %v, want the list", m.activeScreen())
	}

	m = libPress(t, m, "enter")
	m = libPress(t, m, "tab")
	m = libPress(t, m, "i")
	stays(m, "Track Info")
	if m = libPress(t, m, "i"); m.activeScreen() != screenMain {
		t.Fatalf("i from Track Info: screen %v, want the queue", m.activeScreen())
	}
}
