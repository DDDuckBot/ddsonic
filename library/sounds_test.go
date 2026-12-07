package library

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/noise"
)

// Sounds sits beside the music sources, before Search, and holds Ambient
// Sounds (empty without recordings to offer, and saying so) and Generated
// Noise (the four colors, each a playable endless track).
func TestSoundsMenu(t *testing.T) {
	root := Root(Sources{Local: &fakeProvider{name: "Local"}, Sounds: true})
	entries := load(t, root)
	if got := titles(entries); !slices.Equal(got, []string{"Local", "Sounds", "Search"}) {
		t.Fatalf("Music = %v", got)
	}
	if src := entries[1].Source; SourceLabel(src) != "Sounds" {
		t.Errorf("Sounds source %q is labelled %q", src, SourceLabel(src))
	}
	sounds := child(t, root, "Sounds")
	if got := titles(load(t, sounds)); !slices.Equal(got, []string{"Ambient Sounds", "Generated Noise"}) {
		t.Fatalf("Sounds = %v", got)
	}

	rows := load(t, child(t, sounds, "Generated Noise"))
	if got := titles(rows); !slices.Equal(got, []string{"White noise", "Pink noise", "Brown noise", "Gray noise"}) {
		t.Fatalf("Generated Noise = %v", got)
	}
	for _, e := range rows {
		if e.Track == nil {
			t.Fatalf("%s is not playable", e.Title)
		}
		c, ok := noise.Parse(e.Track.Path)
		if !ok || c.Name() != e.Title || !e.Track.Realtime || e.Track.Title != e.Title {
			t.Errorf("%s plays %+v", e.Title, *e.Track)
		}
	}

	ambient := child(t, sounds, "Ambient Sounds")
	if rows := load(t, ambient); len(rows) != 0 {
		t.Errorf("Ambient Sounds = %v, want empty", titles(rows))
	}
	if nl, ok := ambient.(NotedLevel); !ok || len(nl.Note(false)) == 0 {
		t.Error("Ambient Sounds does not say why it is empty")
	}

	if got := titles(load(t, Root(Sources{Local: &fakeProvider{name: "Local"}}))); slices.Contains(got, "Sounds") {
		t.Errorf("Music without Sounds = %v", got)
	}
}

// With recordings to offer, Ambient Sounds lists them, each a playable
// endless track that plays its recording.
func TestAmbientSoundsList(t *testing.T) {
	root := Root(Sources{Sounds: true, AmbientSounds: ambient.Recordings})
	rows := load(t, child(t, child(t, root, "Sounds"), "Ambient Sounds"))
	if len(rows) != len(ambient.Recordings) {
		t.Fatalf("Ambient Sounds = %v", titles(rows))
	}
	for i, e := range rows {
		r := ambient.Recordings[i]
		if e.Track == nil {
			t.Fatalf("%s is not playable", e.Title)
		}
		got, ok := ambient.Parse(e.Track.Path, ambient.Recordings)
		if !ok || got != r || e.Title != r.Title || e.Track.Title != r.Title || !e.Track.Realtime || e.Track.Album != "Ambient Sounds" {
			t.Errorf("%s plays %+v", e.Title, *e.Track)
		}
	}
}
