package library

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
)

// Radio → Recently Played lists the stations and channels as the history
// gives them, most recent first: never re-sorted, no S. A station row plays
// as a station (its track), a channel row queues the channel's songs, and
// Clear empties the history it reads.
func TestRadioRecentlyPlayedListsHistoryInOrder(t *testing.T) {
	channels := snapshotChannels(t)
	zulu := playlist.Track{Path: "https://z.example/live", Title: "Zulu FM", Stream: true, Realtime: true}
	alpha := playlist.Track{Path: "https://a.example/live", Title: "Alpha FM", Stream: true, Realtime: true}
	history := []RecentRow{{Track: &zulu}, {Channel: &ChannelRef{ID: "lofi", Name: "Lofi"}}, {Track: &alpha}}
	cleared := 0
	recent := &RecentlyPlayed{
		List:  func() ([]RecentRow, error) { return history, nil },
		Clear: func() error { cleared++; history = nil; return nil },
	}
	radioMenu := child(t, Root(Sources{Radio: &fakeRadio{fakeProvider{name: "Radio"}}, Channels: channels, RecentlyPlayed: recent}), "Radio")
	if got, want := titles(load(t, radioMenu)), []string{"Favorites", "Recently Played", "Browse Stations"}; !slices.Equal(got, want) {
		t.Fatalf("Radio = %q, want %q", got, want)
	}
	level := child(t, radioMenu, "Recently Played")
	if _, ok := level.(SortableLevel); ok {
		t.Error("Recently Played sorts with S")
	}
	rows := load(t, level)
	if got, want := titles(rows), []string{"Zulu FM", "Lofi", "Alpha FM"}; !slices.Equal(got, want) {
		t.Fatalf("Recently Played = %q, want %q", got, want)
	}
	if rows[0].Track == nil || rows[0].Track.Path != zulu.Path || rows[2].Track == nil {
		t.Errorf("station rows = %+v, %+v", rows[0], rows[2])
	}
	if rows[1].Channel == nil || rows[1].Channel.ID != "lofi" || rows[1].Detail != channelMarker || rows[1].Play == nil {
		t.Fatalf("channel row = %+v", rows[1])
	}
	if played, err := rows[1].Play(t.Context()); err != nil || len(played) != 1 || played[0].Path != "https://songs/lofi/1" {
		t.Errorf("channel row plays %+v, %v", played, err)
	}

	cl, ok := level.(ClearableLevel)
	if !ok {
		t.Fatal("Recently Played cannot be cleared")
	}
	if err := cl.ClearHistory(); err != nil || cleared != 1 {
		t.Fatalf("ClearHistory = %v, cleared %d times", err, cleared)
	}
	if rows := load(t, level); len(rows) != 0 {
		t.Errorf("after clear = %q", titles(rows))
	}

	// Without a history there is no row.
	plain := child(t, Root(Sources{Radio: &fakeRadio{fakeProvider{name: "Radio"}}}), "Radio")
	if slices.Contains(titles(load(t, plain)), "Recently Played") {
		t.Error("Recently Played shown without a history")
	}
}
