package library

// ddsonic: the final focused sorting of Radio → Discover (#297, #301,
// Omakase V §11).

import (
	"context"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// cycleNames is l's orders as the header names them, from the one it
// opens in, once round.
func cycleNames(l SortableLevel) []string {
	var out []string
	for _, s := range l.Sorts() {
		out = append(out, SortName(l, s))
	}
	return out
}

// arranged is l's rows, loaded, in order s.
func arranged(t *testing.T, l Level, s Sort) []string {
	t.Helper()
	cl, ok := l.(CappedLevel)
	if !ok {
		t.Fatalf("%s is not a CappedLevel", l.Title())
	}
	entries, _, err := cl.LoadCapped(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, rows := Arrange(l.(SortableLevel), entries, s)
	return titles(rows)
}

// Trending and Popular keep the directory's own ranking alone: Trending in
// the order the directory sends (most trending first), Popular by votes,
// most first. Neither offers another order to S. Lossless opens Most
// Popular, then A–Z and Z–A; High Quality adds Highest Bitrate, by the
// bitrate the directory reports. No list offers Least Popular any more.
func TestDiscoverListsSortAsApproved(t *testing.T) {
	prov := &fidelityRadio{discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}},
		trending: []playlist.Track{st("Zulu", "https://z.example/"), st("Alpha", "https://a.example/")}}}
	pop := &popularRadio{discoverRadio: prov.discoverRadio, popular: []provider.RankedTrack{
		voted("Bravo", "https://b.example/", 5), voted("Alpha", "https://a.example/", 9), voted("Charlie", "https://c.example/", 5)}}
	discover := child(t, radio(pop, nil, nil, nil), "Discover")
	fidelity := child(t, radio(prov, nil, nil, nil), "Discover")

	for _, c := range []struct {
		name string
		l    Level
		want []string
	}{
		{"Trending Stations", child(t, discover, "Trending Stations"), []string{"Most Trending"}},
		{"Popular Stations", child(t, discover, "Popular Stations"), []string{"Most Popular"}},
		{"Lossless", child(t, fidelity, "Lossless"), []string{"Most Popular", "A–Z", "Z–A"}},
		{"High Quality", child(t, fidelity, "High Quality"), []string{"Most Popular", "A–Z", "Z–A", "Highest Bitrate"}},
	} {
		sl, ok := c.l.(SortableLevel)
		if !ok {
			t.Errorf("%s does not say its order", c.name)
			continue
		}
		if got := cycleNames(sl); !slices.Equal(got, c.want) {
			t.Errorf("%s orders = %q, want %q", c.name, got, c.want)
		}
	}

	trending := child(t, discover, "Trending Stations")
	if got := arranged(t, trending, OpeningSort(trending.(SortableLevel))); !slices.Equal(got, []string{"Zulu", "Alpha"}) {
		t.Errorf("Trending = %q, want the directory's order", got)
	}
	popular := child(t, discover, "Popular Stations")
	if got := arranged(t, popular, OpeningSort(popular.(SortableLevel))); !slices.Equal(got, []string{"Alpha", "Bravo", "Charlie"}) {
		t.Errorf("Popular = %q, want most votes first, ties A–Z", got)
	}
}

// Highest Bitrate lists High Quality by the bitrate the directory reports,
// highest first across both codecs, ties A–Z; a station without one comes
// last. It ranks the whole list as loaded, not a page of it.
func TestHighQualityHighestBitrate(t *testing.T) {
	kbps := func(r provider.RankedTrack, n int) provider.RankedTrack { r.Bitrate = provider.Counted(n); return r }
	prov := &fidelityRadio{discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}},
		highQuality: []provider.RankedTrack{
			kbps(voted("Opus Low", "https://o1.example/", 50), 128),
			kbps(voted("Opus High", "https://o2.example/", 1), 256),
			kbps(voted("MP3 Max", "https://m1.example/", 7), 320),
			voted("Unknown", "https://u.example/", 99),
			kbps(voted("Another 256", "https://m2.example/", 3), 256),
		}}
	hq := child(t, child(t, radio(prov, nil, nil, nil), "Discover"), "High Quality")
	sl := hq.(SortableLevel)
	var bitrate Sort = -1
	for _, s := range sl.Sorts() {
		if SortName(sl, s) == "Highest Bitrate" {
			bitrate = s
		}
	}
	if bitrate < 0 {
		t.Fatal("High Quality offers no Highest Bitrate")
	}
	want := []string{"MP3 Max", "Another 256", "Opus High", "Opus Low", "Unknown"}
	if got := arranged(t, hq, bitrate); !slices.Equal(got, want) {
		t.Errorf("Highest Bitrate = %q, want %q", got, want)
	}
	if got := arranged(t, hq, OpeningSort(sl)); got[0] != "Unknown" {
		t.Errorf("Most Popular = %q, want the most voted first", got)
	}
}
