package library

// ddsonic: Sounds (#47), a listening source beside the music sources:
// Generated Noise and Ambient Sounds.

import (
	"context"

	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/playlist"
)

// SoundsSource is the source recorded on what Sounds plays, for the
// settings pane's SRC.
const SoundsSource = "sounds"

func sounds() Level {
	return Menu("Sounds",
		Entry{Title: "Generated Noise", Open: generatedNoise()},
		Entry{Title: "Ambient Sounds", Open: &notedLevel{
			funcLevel{"Ambient Sounds", func(context.Context) ([]Entry, error) { return nil, nil }},
			[]string{"Ambient recordings are not available yet."},
		}},
	)
}

// generatedNoise lists the noise colors, each an endless track the player
// generates (internal/noise). They are Realtime, like a radio station: no
// length, no track number, and no position to resume at.
func generatedNoise() Level {
	entries := make([]Entry, len(noise.Colors))
	for i, c := range noise.Colors {
		entries[i] = Entry{ID: string(c), Title: c.Name(), Track: &playlist.Track{
			Path:     noise.URI(c),
			Title:    c.Name(),
			Album:    "Generated Noise",
			Realtime: true,
		}}
	}
	return Menu("Generated Noise", entries...)
}

// notedLevel is a funcLevel with a note above its rows.
type notedLevel struct {
	funcLevel
	note []string
}

func (l *notedLevel) Note() []string { return l.note }
