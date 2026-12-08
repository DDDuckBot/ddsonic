package radio

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/playlist"
)

func newRecentAt(t *testing.T) (*RecentStations, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	return LoadRecentStations(), dir
}

// directoryTrack is a directory station as the provider queues it.
func directoryTrack(name, url string) playlist.Track {
	return stationTrack(CatalogStation{Name: name, URL: url, Codec: "MP3", Bitrate: 128, Country: "Norway"})
}

func playedAt(min int) time.Time { return time.Date(2026, 12, 6, 20, min, 0, 0, time.UTC) }

func mustPlayed(t *testing.T, track playlist.Track, at time.Time) PlayedStation {
	t.Helper()
	p, ok := PlayedFromTrack(track)
	if !ok {
		t.Fatalf("PlayedFromTrack(%+v) = not a station", track)
	}
	p.PlayedAt = at
	return p
}

func recentIDs(t *testing.T, s *RecentStations) []string {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range list {
		ids = append(ids, string(p.Kind)+" "+p.ID)
	}
	return ids
}

// Each kind of radio play keeps its own identity: a directory station its
// directory URL (not the stream a wrapper resolved to, nor the ICY song), a
// radios.toml station its stream, a channel's song the channel. Anything
// else is not a station.
func TestPlayedFromTrackKeepsStationIdentity(t *testing.T) {
	wrapped := directoryTrack("Wrapper FM", "https://dir.example/wrapper.pls")
	wrapped.Path = "https://resolved.example/stream"
	wrapped.Title = "Artist - Song"
	song := playlist.Track{Path: "https://songs/lofi/1", Title: "Song", Stream: true,
		ProviderMeta: map[string]string{ChannelMetaID: "lofi", ChannelMetaName: "Lofi"}}
	custom := playlist.Track{Path: "https://custom.example/live", Title: "My Station", Stream: true, Realtime: true}
	for _, tc := range []struct {
		track    playlist.Track
		kind     PlayedKind
		id, name string
	}{
		{wrapped, PlayedDirectory, "https://dir.example/wrapper.pls", "Wrapper FM"},
		{song, PlayedChannel, "lofi", "Lofi"},
		{custom, PlayedStream, "https://custom.example/live", "My Station"},
	} {
		p, ok := PlayedFromTrack(tc.track)
		if !ok || p.Kind != tc.kind || p.ID != tc.id || p.Name != tc.name {
			t.Errorf("PlayedFromTrack(%q) = %+v, %v; want %s %q %q", tc.track.Path, p, ok, tc.kind, tc.id, tc.name)
		}
	}
	for _, track := range []playlist.Track{
		{Path: "/music/a.flac", Title: "Local"},
		{Path: "https://songs/x.mp3", Title: "A file stream", Stream: true},
		{Path: "spotify:track:1", Title: "Spotify"},
		{Path: "file:///tmp/x", Title: "Not HTTP", Stream: true, Realtime: true},
	} {
		if p, ok := PlayedFromTrack(track); ok {
			t.Errorf("PlayedFromTrack(%q) = %+v, want not a station", track.Path, p)
		}
	}
}

// Recently Played holds each station once, most recently played first, on
// disk: playing a station again moves it to the top, and plays saved out of
// order still list by when they were played.
func TestRecentStationsDedupesMostRecentFirst(t *testing.T) {
	s, dir := newRecentAt(t)
	a := directoryTrack("Alpha", "https://a.example/live")
	b := playlist.Track{Path: "https://b.example/live", Title: "Bravo", Stream: true, Realtime: true}
	c := playlist.Track{Path: "https://songs/lofi/1", Stream: true, ProviderMeta: map[string]string{ChannelMetaID: "lofi", ChannelMetaName: "Lofi"}}
	c2 := playlist.Track{Path: "https://songs/lofi/2", Stream: true, ProviderMeta: map[string]string{ChannelMetaID: "lofi", ChannelMetaName: "Lofi"}}
	// The same stream as a directory station and as a radios.toml station
	// are two stations.
	aCustom := playlist.Track{Path: "https://a.example/live", Title: "Alpha (mine)", Stream: true, Realtime: true}
	for _, p := range []PlayedStation{
		mustPlayed(t, a, playedAt(1)),
		mustPlayed(t, b, playedAt(2)),
		mustPlayed(t, c, playedAt(3)),
		mustPlayed(t, a, playedAt(4)),
		mustPlayed(t, c2, playedAt(6)),
		mustPlayed(t, aCustom, playedAt(5)), // saved after, played before c2
	} {
		if err := s.Record(p); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"channel lofi", "stream https://a.example/live", "directory https://a.example/live", "stream https://b.example/live"}
	if got := recentIDs(t, s); !slices.Equal(got, want) {
		t.Fatalf("Recently Played = %q, want %q", got, want)
	}
	// Another ddsonic (or the next start) reads the same history, and a
	// directory station comes back playable as it was queued.
	reloaded := LoadRecentStations()
	if got := recentIDs(t, reloaded); !slices.Equal(got, want) {
		t.Fatalf("reloaded = %q, want %q", got, want)
	}
	list, _ := reloaded.List()
	st, ok := StationFromTrack(list[2].Track())
	if !ok || st.Name != "Alpha" || st.URL != "https://a.example/live" || st.Codec != "MP3" || st.Bitrate != 128 || st.Country != "Norway" {
		t.Errorf("directory station back = %+v, %v", st, ok)
	}
	if tr := list[1].Track(); tr.Path != "https://a.example/live" || tr.Title != "Alpha (mine)" || !tr.Realtime || !tr.Stream {
		t.Errorf("radios.toml station back = %+v", tr)
	}
	if !list[0].PlayedAt.Equal(playedAt(6)) {
		t.Errorf("channel played at %v, want its latest play", list[0].PlayedAt)
	}
	if _, err := os.Stat(filepath.Join(dir, recentFile)); err != nil {
		t.Fatal(err)
	}
}

// The history keeps the most recent RecentCap stations, and Clear empties
// it on disk. A history that cannot be read is never overwritten.
func TestRecentStationsCapClearAndUnreadable(t *testing.T) {
	s, dir := newRecentAt(t)
	for i := range RecentCap + 5 {
		tr := playlist.Track{Path: "https://s.example/" + string(rune('a'+i%26)) + "/" + time.Duration(i).String(), Title: "S", Stream: true, Realtime: true}
		if err := s.Record(mustPlayed(t, tr, playedAt(0).Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List()
	if err != nil || len(list) != RecentCap {
		t.Fatalf("List = %d, %v; want %d", len(list), err, RecentCap)
	}
	if !list[0].PlayedAt.Equal(playedAt(0).Add(time.Duration(RecentCap+4) * time.Second)) {
		t.Errorf("newest = %v", list[0].PlayedAt)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := recentIDs(t, s); len(got) != 0 {
		t.Fatalf("after Clear = %q", got)
	}
	if err := s.Clear(); err != nil {
		t.Fatalf("Clear of an empty history = %v", err)
	}

	path := filepath.Join(dir, recentFile)
	if err := os.Mkdir(path, 0o700); err != nil { // unreadable as a file
		t.Fatal(err)
	}
	if err := s.Record(mustPlayed(t, directoryTrack("A", "https://a.example/"), playedAt(9))); err == nil {
		t.Error("Record over an unreadable history succeeded")
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Errorf("unreadable history replaced: %v", err)
	}
}
