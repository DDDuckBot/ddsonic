package model

// ddsonic: #318. The playback indicator is plain text in the theme's colors
// in every terminal: no symbol a terminal may draw from an emoji font.

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// pictographic are the emoji-capable symbols a terminal may draw from a
// color emoji font, boxed, or two cells wide: U+23F8 (pause button, which
// the indicator used to show), its neighbors, and the variation selectors
// that ask for emoji or text presentation.
func pictographic(r rune) bool {
	return (r >= 0x23E9 && r <= 0x23FA) || r == 0xFE0E || r == 0xFE0F
}

func TestPlaybackIndicatorIsPlainAndAligned(t *testing.T) {
	prev := ui.PanelWidth
	t.Cleanup(func() { ui.PanelWidth = prev })
	ui.PanelWidth = 40
	p := playlist.New()
	p.Add(playlist.Track{Title: "Song"})
	cases := []struct {
		name            string
		playing, paused bool
		want            string
	}{
		{"playing", true, false, "▶ Playing"},
		{"paused", true, true, "Ⅱ Paused"},
		{"stopped", false, false, "■ Stopped"},
	}
	for _, tc := range cases {
		m := Model{player: &playbackFakeEngine{playing: tc.playing, paused: tc.paused}, playlist: p, cachedDur: time.Minute}
		line := m.renderTimeStatus()
		plain := ansi.Strip(line)
		if !strings.HasSuffix(plain, tc.want) {
			t.Errorf("%s: status line %q, want it to end with %q", tc.name, plain, tc.want)
		}
		for _, r := range plain {
			if pictographic(r) {
				t.Errorf("%s: status line %q has %U, which terminals may draw as emoji", tc.name, plain, r)
			}
		}
		// One cell for the symbol, a space, the state: right aligned to the panel.
		symbol := []rune(tc.want)[0]
		if w := lipgloss.Width(string(symbol)); w != 1 || unicode.IsSpace(symbol) {
			t.Errorf("%s: symbol %U is %d cells, want 1", tc.name, symbol, w)
		}
		if w := lipgloss.Width(line); w != ui.PanelWidth {
			t.Errorf("%s: status line is %d cells, want the panel's %d", tc.name, w, ui.PanelWidth)
		}
	}
}
