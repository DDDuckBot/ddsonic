package model

// ddsonic: the album a chained Ogg station names for its song (Cover Duck,
// #38) is admitted only with its title, under the same identity; it is
// input for a later identification and is shown nowhere. Synthetic stations;
// no network.

import (
	"strings"
	"testing"
)

func TestAdmittedTitleCarriesItsAlbum(t *testing.T) {
	engine := &playbackFakeEngine{}
	a, b := synthStation("alpha"), synthStation("bravo")
	m := newAdmissionModel(engine, a, b)

	m = playingStation(t, m, engine, a, 11, "A - One")
	engine.titleEvidence.Album = "Example Album"
	first, ok := m.admitStreamTitle()
	if !ok || first.album != "Example Album" || first.title != "A - One" || first.pipeline != 11 {
		t.Fatalf("A: admitted %+v, %v; want A's song with its album", first, ok)
	}
	if strings.Contains(m.streamTitle, "Example Album") {
		t.Fatalf("the album reached the displayed title %q", m.streamTitle)
	}

	// The next song without an album carries none.
	engine.titleEvidence = installed(11, m.requests.stream, a.Path, 2, "A - Two")
	if got, ok := m.admitStreamTitle(); !ok || got.album != "" {
		t.Fatalf("next song: admitted %+v, %v; want no album", got, ok)
	}

	// A pending start admits nothing, album included.
	engine.titleEvidence = installed(11, m.requests.stream, a.Path, 1, "A - One")
	engine.titleEvidence.Album = "Example Album"
	m, _ = start(t, m, b)
	wantNotAdmitted(t, m, "B pending with A's album shown")
}
