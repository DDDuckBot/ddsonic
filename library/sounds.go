package library

// ddsonic: Sounds (#47), a listening source beside the music sources:
// Ambient Sounds and Generated Noise.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/playlist"
)

// SoundsSource is the source recorded on what Sounds plays, for the
// settings pane's SRC, and Sounds' search tab.
const SoundsSource = catalog.Sounds

func sounds(recordings []ambient.Recording) Level {
	return Menu("Sounds",
		Entry{ID: DestAmbientSounds, Title: "Ambient Sounds", Open: ambientSounds(recordings)},
		Entry{ID: DestGeneratedNoise, Title: "Generated Noise", Open: generatedNoise()},
	)
}

// soundList is one of Sounds' lists, as it is browsed and searched: its
// rows, and each row's description ("" for none), which search matches
// besides the title.
type soundList struct {
	title string
	rows  []Entry
	about []string
}

// soundLists are Sounds' lists, in menu order.
func soundLists(recordings []ambient.Recording) []soundList {
	return []soundList{ambientList(recordings), noiseList()}
}

// ambientSounds lists the ambient recordings, each an endless track that
// the player downloads on its first play and loops (internal/ambient).
// Without recordings, it says they are not available.
func ambientSounds(recordings []ambient.Recording) Level {
	if len(recordings) == 0 {
		return &notedLevel{
			funcLevel{"Ambient Sounds", func(context.Context) ([]Entry, error) { return nil, nil }},
			[]string{"Ambient recordings are not available yet."},
		}
	}
	return Menu("Ambient Sounds", ambientList(recordings).rows...)
}

func ambientList(recordings []ambient.Recording) soundList {
	l := soundList{title: "Ambient Sounds", rows: make([]Entry, len(recordings)), about: make([]string, len(recordings))}
	for i, r := range recordings {
		l.rows[i] = Entry{ID: r.ID, Title: r.Title, Track: &playlist.Track{
			Path:     ambient.URI(r),
			Title:    r.Title,
			Album:    l.title,
			Realtime: true,
		}}
		l.about[i] = r.Description
	}
	return l
}

// generatedNoise lists the noise colors, each an endless track the player
// generates (internal/noise). They are Realtime, like a radio station: no
// length, no track number, and no position to resume at.
func generatedNoise() Level {
	return Menu("Generated Noise", noiseList().rows...)
}

func noiseList() soundList {
	l := soundList{title: "Generated Noise", rows: make([]Entry, len(noise.Colors)), about: make([]string, len(noise.Colors))}
	for i, c := range noise.Colors {
		l.rows[i] = Entry{ID: string(c), Title: c.Name(), Track: &playlist.Track{
			Path:     noise.URI(c),
			Title:    c.Name(),
			Album:    l.title,
			Realtime: true,
		}}
		l.about[i] = c.Description()
	}
	return l
}

// soundMatches is Sounds' search tab for q: the sounds whose title,
// description or list (Ambient Sounds, Generated Noise) matches, under
// their list's heading, in menu order. It reads only what ddsonic holds,
// so it downloads nothing, and a recording matches whether or not it is in
// the cache. Enter on a match plays it with the rest of its list queued, as
// browsing does. A sound is a track: other kinds, a source: other than
// sounds, and an artist: or genre: term find none.
func soundMatches(q catalog.Query, recordings []ambient.Recording) []Entry {
	if q.Empty() || !q.Wants(catalog.SearchTrack) {
		return nil
	}
	if len(q.Providers) > 0 && !slices.Contains(q.Providers, SoundsSource) {
		return nil
	}
	var out []Entry
	for _, l := range soundLists(recordings) {
		tracks, _ := Tracks(l.rows, 0)
		for i, e := range l.rows {
			if !soundMatchesTerms(e.Title, l.about[i], l.title, q.Terms) {
				continue
			}
			e.ID, e.Section, e.Source = e.Track.Path, l.title, SoundsSource
			e.PlayFrom = func(context.Context) ([]playlist.Track, int, error) {
				return slices.Clone(tracks), i, nil
			}
			out = append(out, e)
		}
	}
	return out
}

// soundMatchesTerms reports whether every term matches a sound: its title,
// its description, or its list's title, as the term's field allows.
func soundMatchesTerms(title, about, list string, terms []catalog.Term) bool {
	narrowed := narrowedTerms(terms)
	for _, t := range terms {
		var fields []string
		switch t.Field {
		case catalog.FieldAny:
			fields = []string{title, about, list}
		case catalog.FieldTitle:
			fields = []string{title}
		case catalog.FieldAlbum:
			fields = []string{list}
		}
		if !slices.ContainsFunc(fields, func(f string) bool { return termMatches(f, t, narrowed) }) {
			return false
		}
	}
	return len(terms) > 0
}

// notedLevel is a funcLevel with a note above its rows.
type notedLevel struct {
	funcLevel
	note []string
}

func (l *notedLevel) Note(bool) []string { return l.note }

// SoundName is a sound as the command line names it (#274): its list, its
// ID and its title.
type SoundName struct {
	List, ID, Title string
}

// SoundNames are Sounds' sounds, in menu order, with recordings the
// ambient recordings offered.
func SoundNames(recordings []ambient.Recording) []SoundName {
	var out []SoundName
	for _, l := range soundLists(recordings) {
		for _, e := range l.rows {
			out = append(out, SoundName{List: l.title, ID: e.ID, Title: e.Title})
		}
	}
	return out
}

// PickSound is the sound named name, by its ID or its title in any case,
// as Enter on it in the menu plays it: its list's tracks and its place in
// them. A name that is not exactly one sound's is refused. It reads only
// what ddsonic holds, so it downloads nothing.
func PickSound(name string, recordings []ambient.Recording) ([]playlist.Track, int, error) {
	want := strings.TrimSpace(name)
	var (
		found       []playlist.Track
		at, matches int
	)
	for _, l := range soundLists(recordings) {
		for i, e := range l.rows {
			if want != "" && (strings.EqualFold(want, e.ID) || strings.EqualFold(want, e.Title)) {
				found, at = Tracks(l.rows, i)
				matches++
			}
		}
	}
	switch matches {
	case 1:
		return found, at, nil
	case 0:
		return nil, 0, fmt.Errorf("no sound is called %q; \"%s sound list\" shows them", want, appdir.Name)
	default:
		return nil, 0, fmt.Errorf("%q names more than one sound; \"%s sound list\" shows them", want, appdir.Name)
	}
}

// SoundAt is the sound whose track has path, as SoundNames names it: what
// "ddsonic sound" reports when that track is playing.
func SoundAt(path string, recordings []ambient.Recording) (SoundName, bool) {
	if path == "" {
		return SoundName{}, false
	}
	for _, l := range soundLists(recordings) {
		for _, e := range l.rows {
			if e.Track != nil && e.Track.Path == path {
				return SoundName{List: l.title, ID: e.ID, Title: e.Title}, true
			}
		}
	}
	return SoundName{}, false
}
