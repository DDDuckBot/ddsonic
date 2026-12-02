package model

// ddsonic: S saves an album row of the provider's own search to the
// provider's library (#163).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

type albumSaverProvider struct {
	commandsTestProvider
	saved []string
	err   error
}

func (p *albumSaverProvider) SaveAlbum(_ context.Context, albumID string) error {
	p.saved = append(p.saved, albumID)
	return p.err
}

func albumSaveModel(prov playlist.Provider, results ...playlist.Track) Model {
	return Model{
		playlist: playlist.New(),
		spotSearch: spotSearchState{
			prov:    prov,
			visible: true,
			screen:  spotSearchResults,
			results: results,
		},
	}
}

var keyS = tea.KeyPressMsg{Code: 's', ShiftedCode: 'S', Text: "S", Mod: tea.ModShift}

// pressSave presses S and runs what it returns through Update.
func pressSave(t *testing.T, m Model) Model {
	t.Helper()
	cmd := m.handleSpotSearchKey(keyS)
	if cmd == nil {
		return m
	}
	updated, _ := m.Update(cmd())
	return updated.(Model)
}

func TestSaveAlbumSavesTheSelectedAlbumOnce(t *testing.T) {
	prov := &albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}}
	m := albumSaveModel(prov, albumResult("abc123"), playlist.Track{Title: "A track"})
	if !strings.Contains(m.spotSearchResultsHelpLine(), "Save album") {
		t.Fatalf("help on an album row = %q, want the save key", m.spotSearchResultsHelpLine())
	}

	m = pressSave(t, m)
	if fmt.Sprint(prov.saved) != "[abc123]" {
		t.Fatalf("saved = %v, want [abc123]", prov.saved)
	}
	if !m.spotSearch.visible || m.spotSearch.loading || m.spotSearch.err != "" {
		t.Fatalf("after the save: visible %v, loading %v, err %q; want the search open and idle", m.spotSearch.visible, m.spotSearch.loading, m.spotSearch.err)
	}
	if want := `Saved "abc123" to your Spotify library`; m.status.text != want {
		t.Fatalf("status = %q, want %q", m.status.text, want)
	}
	if m.playlist.Len() != 0 {
		t.Fatal("saving an album changed the queue")
	}
}

func TestSaveAlbumIsOnlyForAlbumRowsOfAnAlbumSaver(t *testing.T) {
	saver := func() *albumSaverProvider {
		return &albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}}
	}
	tests := map[string]func() (Model, *albumSaverProvider){
		"a track row": func() (Model, *albumSaverProvider) {
			p := saver()
			return albumSaveModel(p, playlist.Track{Title: "A track"}), p
		},
		"while busy": func() (Model, *albumSaverProvider) {
			p := saver()
			m := albumSaveModel(p, albumResult("abc123"))
			m.spotSearch.loading = true
			return m, p
		},
		"inside an opened album": func() (Model, *albumSaverProvider) {
			p := saver()
			m := albumSaveModel(p, albumResult("abc123"))
			m.spotSearch.album = &spotSearchAlbum{title: "abc123"}
			return m, p
		},
	}
	for name, build := range tests {
		t.Run(name, func(t *testing.T) {
			m, p := build()
			if strings.Contains(m.spotSearchResultsHelpLine(), "Save album") {
				t.Errorf("help offers the save: %q", m.spotSearchResultsHelpLine())
			}
			pressSave(t, m)
			if len(p.saved) != 0 {
				t.Errorf("saved %v", p.saved)
			}
		})
	}

	t.Run("a provider that cannot save albums", func(t *testing.T) {
		m := albumSaveModel(commandsTestProvider{name: "Navidrome"}, albumResult("abc123"))
		if strings.Contains(m.spotSearchResultsHelpLine(), "Save album") {
			t.Errorf("help offers the save: %q", m.spotSearchResultsHelpLine())
		}
		if cmd := m.handleSpotSearchKey(keyS); cmd != nil {
			t.Error("S returned a command")
		}
	})
}

func TestSaveAlbumFailureSaysWhatIsKnown(t *testing.T) {
	refused := fmt.Errorf("spotify: refused: %w", provider.ErrNotApplied)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{refused, "The album was not saved: "},
		{context.DeadlineExceeded, "The album may or may not have been saved (check your Spotify library): "},
	} {
		prov := &albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}, err: tc.err}
		m := pressSave(t, albumSaveModel(prov, albumResult("abc123")))
		if !strings.HasPrefix(m.spotSearch.err, tc.want) {
			t.Errorf("%v: error = %q, want it to start %q", tc.err, m.spotSearch.err, tc.want)
		}
		if len(prov.saved) != 1 {
			t.Errorf("%v: sent %d times, want once", tc.err, len(prov.saved))
		}
	}
}

func TestStaleSaveAlbumResultIsIgnored(t *testing.T) {
	prov := &albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}, err: errors.New("late")}
	m := albumSaveModel(prov, albumResult("abc123"))
	cmd := m.handleSpotSearchKey(keyS)
	m.closeSpotSearch()
	updated, _ := m.Update(cmd())
	m = updated.(Model)
	if m.spotSearch.err != "" {
		t.Fatalf("a save the closed search started reported %q", m.spotSearch.err)
	}
}
