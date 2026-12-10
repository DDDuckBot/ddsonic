package model

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
)

// patternSearch is newSelectorSearch's search whose load fails for a
// query fail names, as the library's does for a malformed /pattern/.
type patternSearch struct {
	catalogSearch
	fail func(q string) error
}

func (s patternSearch) WithQuery(q string) library.SearchLevel {
	return patternSearch{s.catalogSearch.WithQuery(q).(catalogSearch), s.fail}
}

func (s patternSearch) Load(ctx context.Context) ([]library.Entry, error) {
	if err := s.fail(s.query); err != nil {
		*s.loads = append(*s.loads, s.query)
		return nil, err
	}
	return s.catalogSearch.Load(ctx)
}

func newPatternSearch(t *testing.T) (Model, *[]string) {
	t.Helper()
	m, loads := newSelectorSearch(t, selectorRows)
	search := m.lib.stack[0].entries[0].Open.(catalogSearch)
	failing := patternSearch{search, func(q string) error {
		if q := catalog.ParseQuery(q); q.PatternErr != nil {
			return errors.New("invalid pattern " + q.PatternErr.Error())
		}
		return nil
	}}
	return newLibraryModel(library.Menu("Music", library.Entry{Title: "Search", Open: failing})), loads
}

// A malformed /pattern/ says why in place of the results, and its rows
// never mix with the last query's; fixed, the results return. The
// selectors stay where they were.
func TestSearchBadPatternSaysWhy(t *testing.T) {
	m, _ := newPatternSearch(t)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	m = libPress(t, m, "shift+right") // Local: Artists
	m = typeText(t, m, " /(b/")
	body := m.renderLibraryBody()
	if !strings.Contains(body, "invalid pattern /(b/: missing closing )") || strings.Contains(body, "Berg") {
		t.Errorf("body %q, want the error alone", body)
	}
	m = libPress(t, m, "left")
	m = typeText(t, m, ")")
	if sl, _ := m.libSearchLevel(); sl.Query() != "b /(b)/" {
		t.Fatalf("query %q", sl.Query())
	}
	if got := libRowTitles(m); !slices.Equal(got, []string{"Berg"}) || m.lib.searchTab != catalog.Local || m.lib.searchType != "Artists" {
		t.Errorf("fixed: rows %v in %q/%q, want Local's artists", got, m.lib.searchTab, m.lib.searchType)
	}
}

// A pattern is the query's text: a source: inside it is no retired
// operator, and the status line says nothing.
func TestSearchPatternIsNoRetiredOperator(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, `/a source:local b/ `)
	if m.status.text != "" {
		t.Errorf("status %q, want none", m.status.text)
	}
	m = typeText(t, m, "type:albums")
	if !strings.Contains(m.status.text, "ignores type:albums") {
		t.Errorf("status %q, want type:albums ignored", m.status.text)
	}
}

// The query syntax, a /pattern/ with it, is contextual help: ?'s
// keymap lists it in search, while the screen and its key bar do not.
func TestSearchSyntaxInKeymapOnly(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	for _, focus := range []string{"query", "results"} {
		if focus == "results" {
			m = typeText(t, m, "b")
			m = libPress(t, m, "enter")
		}
		var keymap []string
		for _, e := range m.libraryKeymapEntries() {
			keymap = append(keymap, e.key+" "+e.action)
		}
		joined := strings.Join(keymap, "\n")
		for _, want := range []string{`"…"`, "artist: album: title: genre:", "/…/", "Regular expression"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s keymap lacks %q:\n%s", focus, want, joined)
			}
		}
		screen := m.renderLibraryBody() + strings.Join(m.libKeyBarLines(200), " ")
		if strings.Contains(screen, "/…/") || strings.Contains(screen, "Regular") {
			t.Errorf("%s screen teaches the syntax: %q", focus, screen)
		}
	}
	m = libPress(t, m, "esc")
	m = libPress(t, m, "esc")
	for _, e := range m.libraryKeymapEntries() {
		if e.key == "/…/" {
			t.Error("the keymap lists search's syntax outside search")
		}
	}
}
