package model

// ddsonic: broadcaster-supplied current-track artwork (Cover Duck, #38) is
// admitted only with its title, under the same station, generation,
// pipeline and revision, and is shown nowhere yet. Synthetic stations and
// addresses; no network.

import (
	"errors"
	"testing"

	"github.com/bjarneo/cliamp/player"
)

const broadcasterArt = "https://art.invalid/broadcaster/0001.jpg"

var synthBroadcasterArt = player.BroadcasterArtwork{URL: broadcasterArt, Field: player.ArtworkFieldICYAmg}

func withArtwork(e player.StreamTitleEvidence, art player.BroadcasterArtwork) player.StreamTitleEvidence {
	e.Artwork = art
	return e
}

func TestAdmittedTitleCarriesItsArtwork(t *testing.T) {
	engine := &playbackFakeEngine{}
	a, b := synthStation("alpha"), synthStation("bravo")
	m := newAdmissionModel(engine, a, b)

	// A plays with artwork named for its song: admitted with its identity.
	m = playingStation(t, m, engine, a, 11, "A - One")
	engine.titleEvidence = withArtwork(engine.titleEvidence, synthBroadcasterArt)
	first, ok := m.admitStreamTitle()
	if !ok || first.artwork != synthBroadcasterArt || first.station != a.Meta("radio.url") || first.pipeline != 11 || first.rev != 1 {
		t.Fatalf("A: admitted %+v, %v; want A's song with its artwork", first, ok)
	}

	// The same song without artwork is a new revision and carries none.
	engine.titleEvidence = installed(11, m.requests.stream, a.Path, 2, "A - One")
	if got, ok := m.admitStreamTitle(); !ok || got.artwork != (player.BroadcasterArtwork{}) || got == first {
		t.Fatalf("A withdrawn: admitted %+v, %v; want no artwork under a new revision", got, ok)
	}

	// A pending start admits nothing, artwork included, even though the
	// player still shows A's evidence.
	engine.titleEvidence = withArtwork(installed(11, m.requests.stream, a.Path, 1, "A - One"), synthBroadcasterArt)
	m, msg := start(t, m, b)
	wantNotAdmitted(t, m, "B pending with A's artwork shown")

	// A failed start admits nothing.
	engine.titleEvidence = withArtwork(installed(12, m.requests.stream, b.Path, 1, "B - Two"), synthBroadcasterArt)
	msg.err = errors.New("synthetic: station unavailable")
	m = deliverStart(m, msg)
	wantNotAdmitted(t, m, "B failed")

	// A→B→A: the return to A, with the same song and the same artwork, is
	// a different admitted value, so nothing decided for the first visit
	// can be taken for the second.
	m = playingStation(t, m, engine, b, 13, "B - Two")
	m = playingStation(t, m, engine, a, 14, "A - One")
	engine.titleEvidence = withArtwork(engine.titleEvidence, synthBroadcasterArt)
	again, ok := m.admitStreamTitle()
	if !ok || again.artwork != synthBroadcasterArt {
		t.Fatalf("A again: admitted %+v, %v", again, ok)
	}
	if again == first || again.gen == first.gen || again.pipeline == first.pipeline {
		t.Fatalf("A again = %+v, the same identity as the first visit %+v", again, first)
	}
}

// Admitted broadcaster artwork is not shown: Track Info keeps the station
// artwork, or nothing, and never asks for the broadcaster's address. Showing
// it waits on the station's permission and a retrieval that refuses private
// and local addresses.
func TestBroadcasterArtworkIsNotShown(t *testing.T) {
	f := &fakeArt{have: map[string]bool{stationA: true, broadcasterArt: true}}
	m, eng := radioArtModel(t, f)
	m.streamRequest = streamRequestRecord{gen: m.requests.stream, path: radioA, station: radioA, state: streamRequestStarted}
	eng.titleEvidence = withArtwork(installed(21, m.requests.stream, radioA, 1, "Artist - Song"), synthBroadcasterArt)
	if got, ok := m.admitStreamTitle(); !ok || got.artwork != synthBroadcasterArt {
		t.Fatalf("admitted %+v, %v; want the broadcaster artwork admitted", got, ok)
	}

	m, _ = press(t, m, "i")
	if shown(m) != stationA {
		t.Fatalf("Track Info shows %q, want the station artwork", shown(m))
	}
	m, _ = press(t, m, "esc")

	m, _ = send(t, m, stationArtworkMsg{station: radioA}) // no station artwork
	m, _ = press(t, m, "i")
	if hasArt(m) {
		t.Fatalf("Track Info shows %q, want nothing", shown(m))
	}
	if f.calls != 1 {
		t.Fatalf("%d loads, want only the station artwork's one", f.calls)
	}
}
