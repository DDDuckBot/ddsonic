package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	radiodir "github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/provider"
)

// The radio directory offers Lossless and High Quality.
var _ fidelityDiscovery = (*radiodir.Provider)(nil)

// fidelityRadio is a Discover radio whose directory also lists the stations
// it reports as lossless or high quality, recording each lookup.
type fidelityRadio struct {
	discoverRadio
	lossless, highQuality []provider.RankedTrack
	cut                   bool
	fail                  error
}

func (r *fidelityRadio) LosslessStations(ctx context.Context) ([]provider.RankedTrack, bool, error) {
	r.asked = append(r.asked, "lossless")
	return slices.Clone(r.lossless), r.cut, r.fail
}

func (r *fidelityRadio) HighQualityStations(ctx context.Context) ([]provider.RankedTrack, bool, error) {
	r.asked = append(r.asked, "high quality")
	return slices.Clone(r.highQuality), r.cut, r.fail
}

func (*fidelityRadio) FidelityLimit() int { return 100 }

func voted(name, url string, votes int) provider.RankedTrack {
	return provider.RankedTrack{Track: st(name, url), Votes: provider.Counted(votes)}
}

// Discover lists Lossless and High Quality after Trending and Surprise Me,
// whether or not the station directory has been imported, and no longer
// the tag-only High-Fidelity shelf; Genres & Moods still follows once the
// directory is imported. Listing Discover asks nothing.
func TestDiscoverListsLosslessAndHighQuality(t *testing.T) {
	prov := &fidelityRadio{discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}}}
	online := []string{"Trending Stations", "Surprise Me", "Lossless", "High Quality"}
	if got := titles(load(t, child(t, radio(prov, nil, nil, nil), "Discover"))); !slices.Equal(got, online) {
		t.Errorf("without a directory Discover = %q, want %q", got, online)
	}
	dir := &fakeDirectory{size: 10, imported: true}
	if got, want := titles(load(t, child(t, radio(prov, nil, nil, dir), "Discover"))), append(slices.Clone(online), "Genres & Moods"); !slices.Equal(got, want) {
		t.Errorf("after an import Discover = %q, want %q", got, want)
	}
	if len(prov.asked) != 0 || len(dir.calls) != 0 {
		t.Errorf("listing Discover asked %q and read %q", prov.asked, dir.calls)
	}
}

// Each list asks its lookup once when it opens, lists the stations as
// directory stations ranked by votes (it opens Most Popular, and S sorts the
// rows it has), and says above them what the directory reports for them and
// that no stream was checked. A cut list says it is limited.
func TestFidelityListsSayWhatIsReported(t *testing.T) {
	prov := &fidelityRadio{
		discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}},
		lossless:      []provider.RankedTrack{voted("Zulu Flac", "https://z", 3), voted("Alpha Flac", "https://a", 9)},
		highQuality:   []provider.RankedTrack{voted("Opus Good", "https://o", 1), voted("Mp3 Good", "https://m", 7)},
	}
	discover := child(t, radio(prov, nil, nil, nil), "Discover")
	for _, tc := range []struct {
		title, lookup string
		rows          []string
		says          []string
	}{
		{"Lossless", "lossless", []string{"Alpha Flac <https://a>", "Zulu Flac <https://z>"},
			[]string{"reports as flac", "not checked"}},
		{"High Quality", "high quality", []string{"Mp3 Good <https://m>", "Opus Good <https://o>"},
			[]string{"reports as opus at 128 kbps or more", "mp3 at 256 kbps or more", "aac", "not checked"}},
	} {
		prov.asked = nil
		l := child(t, discover, tc.title)
		rows := load(t, l)
		if got := trackRows(t, rows); !slices.Equal(got, tc.rows) {
			t.Errorf("%s = %q, want %q", tc.title, got, tc.rows)
		}
		if !slices.Equal(prov.asked, []string{tc.lookup}) {
			t.Errorf("%s asked %q, want one %s lookup", tc.title, prov.asked, tc.lookup)
		}
		sl, ok := l.(SortableLevel)
		if !ok || sl.Ranking() != RankVotes || sl.Sorts()[0] != SortMost {
			t.Errorf("%s does not open Most Popular by votes", tc.title)
		}
		if _, ok := l.(CappedLevel); !ok {
			t.Fatalf("%s cannot say it was cut", tc.title)
		}
		note := strings.ToLower(strings.Join(noteOf(l, false), " "))
		for _, want := range tc.says {
			if !strings.Contains(note, want) {
				t.Errorf("%s note %q does not say %q", tc.title, note, want)
			}
		}
		for _, claim := range []string{"verified", "detected", "actual", "bit-perfect", "tagged"} {
			if strings.Contains(note, claim) {
				t.Errorf("%s note %q claims %q", tc.title, note, claim)
			}
		}
		if cutNote := strings.Join(noteOf(l, true), " "); !strings.Contains(cutNote, "Limited to 100") {
			t.Errorf("%s cut note = %q, want it limited", tc.title, cutNote)
		}
	}

	prov.fail = errors.New("radio-browser: HTTP 503")
	if _, err := child(t, discover, "Lossless").Load(context.Background()); err == nil {
		t.Error("a failed lookup listed no error")
	}
}
