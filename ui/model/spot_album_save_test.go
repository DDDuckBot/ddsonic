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

// searchingAlbumSaver also searches, and records whether the context each
// request ran under had been cancelled.
type searchingAlbumSaver struct {
	albumSaverProvider
	saveCtxErr   error
	searchCtxErr error
	searches     int
}

func (p *searchingAlbumSaver) SaveAlbum(ctx context.Context, albumID string) error {
	p.saveCtxErr = ctx.Err()
	return p.albumSaverProvider.SaveAlbum(ctx, albumID)
}

func (p *searchingAlbumSaver) SearchTracks(ctx context.Context, _ string, _ int) ([]playlist.Track, error) {
	p.searches++
	p.searchCtxErr = ctx.Err()
	return nil, ctx.Err()
}

var (
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
)

// Leaving the results while a save is in flight goes back as usual and does
// not cancel the save, which still reports its outcome; and the save's result
// does not cancel a search started since.
func TestSaveAlbumSurvivesLeavingAndAnotherSearch(t *testing.T) {
	prov := &searchingAlbumSaver{albumSaverProvider: albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}}}
	m := albumSaveModel(prov, albumResult("abc123"))
	m.spotSearch.query = "nofx"

	save := m.handleSpotSearchKey(keyS)
	if save == nil || !m.spotSaving {
		t.Fatal("S did not start the save")
	}
	if m.spotSearchBusy() {
		t.Fatal("the save holds the search busy")
	}
	if cmd := m.handleSpotSearchKey(keyS); cmd != nil {
		t.Fatal("S sent a second save while the first is in flight")
	}

	m.handleSpotSearchKey(keyEsc)
	if m.spotSearch.screen != spotSearchInput {
		t.Fatalf("Esc during the save: screen %v, want the query", m.spotSearch.screen)
	}
	search := m.handleSpotSearchKey(keyEnter)
	if search == nil || !m.spotSearch.loading {
		t.Fatal("Enter did not start another search while the save is in flight")
	}

	updated, _ := m.Update(save())
	m = updated.(Model)
	if prov.saveCtxErr != nil {
		t.Fatalf("the save ran under a cancelled context: %v", prov.saveCtxErr)
	}
	if fmt.Sprint(prov.saved) != "[abc123]" {
		t.Fatalf("saved = %v, want [abc123] once", prov.saved)
	}
	if want := `Saved "abc123" to your Spotify library`; m.status.text != want {
		t.Fatalf("status = %q, want %q", m.status.text, want)
	}
	if m.spotSaving {
		t.Fatal("the save is still marked in flight")
	}

	if !m.spotSearch.loading {
		t.Fatal("the save's result ended the newer search")
	}
	search()
	if prov.searches != 1 || prov.searchCtxErr != nil {
		t.Fatalf("the newer search: %d sent, context error %v; want 1 and none", prov.searches, prov.searchCtxErr)
	}
}

// A save outlives the search it was started from: closed before the answer,
// the outcome is still said, on the status line.
func TestSaveAlbumReportsAfterTheSearchIsClosed(t *testing.T) {
	prov := &albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}, err: context.DeadlineExceeded}
	m := albumSaveModel(prov, albumResult("abc123"))
	cmd := m.handleSpotSearchKey(keyS)
	m.closeSpotSearch()
	updated, _ := m.Update(cmd())
	m = updated.(Model)
	if want := "The album may or may not have been saved (check your Spotify library): "; !strings.HasPrefix(m.status.text, want) {
		t.Fatalf("status = %q, want it to start %q", m.status.text, want)
	}
	if m.spotSearch.visible || m.spotSearch.err != "" {
		t.Fatalf("the closed search changed: visible %v, err %q", m.spotSearch.visible, m.spotSearch.err)
	}
}

// Only the latest save reports.
func TestStaleSaveAlbumResultIsIgnored(t *testing.T) {
	prov := &albumSaverProvider{commandsTestProvider: commandsTestProvider{name: "Spotify"}, err: errors.New("late")}
	m := albumSaveModel(prov, albumResult("abc123"))
	cmd := m.handleSpotSearchKey(keyS)
	stale := cmd().(spotAlbumSavedMsg)
	stale.gen--
	updated, _ := m.Update(stale)
	m = updated.(Model)
	if m.spotSearch.err != "" || !m.spotSaving {
		t.Fatalf("a stale save result was taken: err %q, saving %v", m.spotSearch.err, m.spotSaving)
	}
}
