package model

// ddsonic: the grounded ICY StreamUrl cover (Pretty Good Duck, #38) reaches
// Track Info only as broadcaster artwork on the admitted title, the same
// path as amgArtworkURL: its generation, pipeline and revision decide, so a
// cover never outlives its song, its playback or its pipeline. The player's
// parser decides which StreamUrl is a cover
// (player.TestICYStreamURLCoverConvention); a generic one reaches the
// evidence as no artwork. Loopback fakes only; nothing reaches a real host.

import (
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/player"
)

func TestRadioStreamURLCoverFollowsItsAdmittedSong(t *testing.T) {
	var logged []string
	prev := artProvenanceLog
	artProvenanceLog = func(s string) { logged = append(logged, s) }
	t.Cleanup(func() { artProvenanceLog = prev })

	c1 := player.BroadcasterArtwork{URL: "http://img.radioparadise.com/covers/l/S000000001.jpg", Field: player.ArtworkFieldICYStreamURLCover}
	c2 := player.BroadcasterArtwork{URL: "http://img.radioparadise.com/covers/l/S000000002.jpg", Field: player.ArtworkFieldICYStreamURLCover}
	fx, fa := newFxService(t), newFxAlbum(t)
	art := &fakeArt{have: map[string]bool{stationLogo: true, c1.URL: true, c2.URL: true}}
	m, engine, _, _, s := priorityStation(t, fx, fa, art, false) // the artwork setting alone

	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{}, c1)
	m = openInfo(t, m)
	m = settle(t, m)
	if key := shown(m); key != c1.URL {
		t.Fatalf("Track Info shows %q, want the song's StreamUrl cover", key)
	}

	// The same song, its cover changed: a new revision, the new cover.
	m = observeID(t, m, engine, s, 1, 2, 1, songA, player.AlbumID{}, c2)
	m = settle(t, m)
	if key := shown(m); key != c2.URL {
		t.Fatalf("same song, new cover: Track Info shows %q", key)
	}

	// The next song with only a generic StreamUrl (no artwork in the
	// evidence): the station's logo.
	m = observeID(t, m, engine, s, 1, 3, 2, songB, player.AlbumID{}, player.BroadcasterArtwork{})
	m = settle(t, m)
	if key := shown(m); key != stationLogo {
		t.Fatalf("generic StreamUrl: Track Info shows %q, want the station's logo", key)
	}

	// Restarted: the old pipeline still reports a cover for the old song.
	// Neither the pending start nor the new playback admits it.
	old := installed(1, m.requests.stream, s.Path, 4, songA)
	old.Artwork = c1
	engine.titleEvidence = old
	m, msg := start(t, m, s)
	m = settle(t, m)
	if key := shown(m); key == c1.URL {
		t.Fatal("pending restart shows the old pipeline's cover")
	}
	m = deliverStart(m, msg)
	m = settle(t, m)
	if key := shown(m); key == c1.URL {
		t.Fatal("restarted playback shows the old pipeline's cover")
	}
	m = observeID(t, m, engine, s, 2, 1, 1, songA, player.AlbumID{}, c2)
	m = settle(t, m)
	if key := shown(m); key != c2.URL {
		t.Fatalf("new pipeline's cover: Track Info shows %q", key)
	}

	// Budget: each cover fetched once, through the guard; nothing else sent.
	n := map[string]int{}
	for _, r := range art.refs {
		if !r.Guarded {
			t.Errorf("unguarded load %q", r.Key)
		}
		n[r.URL]++
	}
	if n[c1.URL] != 1 || n[c2.URL] != 1 {
		t.Errorf("loads %v, want each cover once", n)
	}
	if len(fx.hits())+len(fa.hits()) != 0 {
		t.Errorf("MusicBrainz requests with enrichment off: %q %q", fx.hits(), fa.hits())
	}

	// Provenance stays in fixed words.
	sawCover := false
	for _, l := range logged {
		if strings.Contains(l, "://") || strings.Contains(l, "radioparadise") || strings.Contains(l, "S00000000") {
			t.Errorf("provenance carries an address: %q", l)
		}
		sawCover = sawCover || strings.HasPrefix(l, "radio artwork: showing "+provBroadcaster)
	}
	if !sawCover {
		t.Errorf("no broadcaster provenance logged: %q", logged)
	}
}
