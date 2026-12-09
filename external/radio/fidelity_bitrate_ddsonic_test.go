package radio

// ddsonic: High Quality's Highest Bitrate (Omakase V §11) ranks by the
// bitrate the directory reports, carried beside each station as its votes
// are. Offline: the loopback fixture directory of fidelity_ddsonic_test.go.

import (
	"context"
	"testing"

	"github.com/bjarneo/cliamp/provider"
)

// Each listed station carries the bitrate the directory reported for it,
// and none where it reported 0 (not known), from the same requests as
// before: sorting asks nothing more.
func TestFidelityStationsCarryTheirReportedBitrate(t *testing.T) {
	asked := discoverDirectory(t, fidelityFixture)
	p := newTestProvider(t)
	hq, _, err := p.HighQualityStations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lossless, _, err := p.LosslessStations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]provider.Count{
		"Opus Good": provider.Counted(128), "Mp3 Good": provider.Counted(320),
		"Flac One": {}, "Flac Lower": provider.Counted(1411),
	}
	for _, r := range append(hq, lossless...) {
		name := r.Track.Meta("radio.name")
		if w, ok := want[name]; !ok || r.Bitrate != w {
			t.Errorf("%s bitrate = %+v, want %+v", name, r.Bitrate, w)
		}
	}
	if n := len(asked()); n != 3 {
		t.Errorf("asked %d times, want 3: High Quality's two codecs and Lossless's one", n)
	}
}
