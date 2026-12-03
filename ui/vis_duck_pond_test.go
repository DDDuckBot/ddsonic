package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// duckPondBands is a full mix at a moderate level: strong lows, softer highs,
// and the empty top band most encoded music has.
var duckPondBands = []float64{0.74, 0.71, 0.66, 0.60, 0.56, 0.52, 0.47, 0.41, 0.34, 0.04}

func scaledDuckPondBands(level float64) []float64 {
	out := make([]float64, len(duckPondBands))
	for i, b := range duckPondBands {
		out[i] = b * level
	}
	return out
}

func newDuckPondVisualizer(t *testing.T, cols, rows int) (*Visualizer, *duckPondDriver) {
	t.Helper()
	v := NewVisualizer(44100)
	mode, ok := StringToVisModeExact("Duck Pond")
	if !ok {
		t.Fatal(`"Duck Pond" is not a visualizer mode`)
	}
	v.Mode = mode
	v.Cols, v.Rows = cols, rows
	d, ok := v.syncDriverMode().(*duckPondDriver)
	if !ok {
		t.Fatalf("driver = %T, want *duckPondDriver", v.syncDriverMode())
	}
	return v, d
}

// playingCtx feeds fixed bands through the production tick path: Tick ->
// defaultDriverTick -> SmoothedBands -> the driver's envelopes.
func playingCtx(now time.Time, bands []float64) VisTickContext {
	return VisTickContext{Now: now, Playing: true, Analyze: func(VisAnalysisSpec) []float64 {
		return append([]float64(nil), bands...)
	}}
}

func tickDuckPond(v *Visualizer, start time.Time, n int, bands []float64) time.Time {
	now := start
	for range n {
		now = now.Add(TickFast)
		v.Tick(playingCtx(now, bands))
	}
	return now
}

func TestDuckPondIsNamedAndOrderedAfterExistingModes(t *testing.T) {
	if VisDuckPond != VisRedSector+1 || VisNone != VisDuckPond+1 {
		t.Fatalf("VisDuckPond = %d between RedSector %d and None %d; want it last before None", VisDuckPond, VisRedSector, VisNone)
	}
	names := VisModeNames()
	for mode, want := range map[VisMode]string{VisBars: "Bars", VisLogo: "Logo", VisRedSector: "RedSector", VisDuckPond: "Duck Pond", VisNone: "None"} {
		if names[mode] != want {
			t.Errorf("VisModeNames()[%d] = %q, want %q", mode, names[mode], want)
		}
	}
	for _, name := range []string{"Duck Pond", "duck pond", "DUCK POND"} {
		if mode, ok := StringToVisModeExact(name); !ok || mode != VisDuckPond {
			t.Errorf("StringToVisModeExact(%q) = %d, %t; want Duck Pond", name, mode, ok)
		}
	}
	if !slices.Contains(PublicVisModeNames(), "Duck Pond") {
		t.Error("PublicVisModeNames() does not offer Duck Pond")
	}
	v := NewVisualizer(44100)
	v.Mode = VisRedSector
	v.CycleMode()
	if v.ModeName() != "Duck Pond" {
		t.Errorf("cycling from RedSector reaches %q, want Duck Pond", v.ModeName())
	}
	v.CycleMode()
	if v.Mode != VisNone {
		t.Errorf("cycling from Duck Pond reaches %q, want None", v.ModeName())
	}
}

// Every size the layout can hand the panel renders exactly cols x rows, and
// the frame needs no clipping by fitVisualizerFrame. One visualizer is resized
// through all of them, as a terminal being dragged would.
func TestDuckPondFillsEveryPanelSizeExactly(t *testing.T) {
	v, _ := newDuckPondVisualizer(t, 80, 7)
	now := tickDuckPond(v, time.Unix(1, 0), 20, duckPondBands)
	for _, cols := range []int{1, 2, 5, 12, 13, 19, 20, 24, 40, 79, 80, 81, 120, 200} {
		for _, rows := range []int{1, 2, 3, 4, 5, 6, 7, 8, 10, 12, 14, 20, 40} {
			v.Cols, v.Rows = cols, rows
			now = tickDuckPond(v, now, 2, duckPondBands)

			restore := WithPanelWidth(cols)
			raw := v.syncDriverMode().Render(v)
			restore()
			if fitted := v.Render(); fitted != raw {
				t.Fatalf("%dx%d: frame was changed by fitting; the driver must fill the panel itself", cols, rows)
			}
			lines := strings.Split(raw, "\n")
			if len(lines) != rows {
				t.Fatalf("%dx%d: %d lines, want %d", cols, rows, len(lines), rows)
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w != cols {
					t.Fatalf("%dx%d: line %d is %d cells wide, want %d: %q", cols, rows, i, w, cols, line)
				}
				if !strings.HasSuffix(line, "\x1b[0m") {
					t.Fatalf("%dx%d: line %d does not end with a reset: %q", cols, rows, i, line)
				}
			}
		}
	}
}

func TestDuckPondPicksABirdDrawnForThePanel(t *testing.T) {
	tests := []struct {
		cols, rows int
		art        []string
		scale      int
	}{
		{80, 3, duckPondTinyArt, 1},
		{80, 5, duckPondTinyArt, 1},
		{80, 7, duckPondCompactArt, 1},
		{24, 7, duckPondCompactArt, 1},
		{23, 7, duckPondTinyArt, 1},
		{80, 10, duckPondCompactArt, 1},
		{80, 14, duckPondLargeArt, 1},
		{80, 20, duckPondLargeArt, 1},
		{80, 40, duckPondLargeArt, 2},
		{60, 40, duckPondLargeArt, 1},
	}
	for _, tc := range tests {
		l := duckPondLayout(tc.cols, tc.rows*2)
		if l.sprite.h != len(tc.art) || l.scale != tc.scale {
			t.Errorf("%dx%d: bird of %d rows at x%d, want %d rows at x%d", tc.cols, tc.rows, l.sprite.h, l.scale, len(tc.art), tc.scale)
		}
	}

	// At the default height the compact bird is whole at the top of his bob
	// and still has water below him.
	l := duckPondLayout(80, DefaultVisRows*2)
	if top := l.waterline - l.bobPx - l.sprite.above; top < 0 {
		t.Errorf("7 rows: bird's crown is clipped at the top of his bob (top pixel %d)", top)
	}
	if water := l.pixRows - l.waterline; water < 4 {
		t.Errorf("7 rows: %d pixel rows of water, want at least two cells", water)
	}
	if l.left+l.sprite.w/2 != 40 {
		t.Errorf("7 rows: bird centred on column %d, want 40", l.left+l.sprite.w/2)
	}
}

// Short panels keep the bird's head: he never rises past the top row, so the
// crown, eye and bill stay in the frame however little room there is.
func TestDuckPondKeepsTheHeadOnShortPanels(t *testing.T) {
	for _, rows := range []int{3, 4, 5, 6, 7} {
		v, d := newDuckPondVisualizer(t, 80, rows)
		tickDuckPond(v, time.Unix(1, 0), 30, duckPondBands)
		v.Render()
		for name, c := range map[string]uint8{"crown": dpHeadSheen, "eye": dpEye, "bill": dpBill} {
			if !slices.Contains(d.pix, c) {
				t.Errorf("%d rows: the %s is not in the frame", rows, name)
			}
		}
	}
}

func TestDuckPondUsesFixedTruecolorAndLeavesSkyToTheTerminal(t *testing.T) {
	v, _ := newDuckPondVisualizer(t, 80, 7)
	tickDuckPond(v, time.Unix(1, 0), 10, duckPondBands)
	frame := v.Render()
	for name, c := range map[string]uint8{"head": dpHead, "bill": dpBill, "ring": dpRing, "chest": dpChest, "flank": dpFlank, "water": dpWater2} {
		if !strings.Contains(frame, duckPondRGBParams(c)) {
			t.Errorf("frame lacks the %s colour %s", name, duckPondRGBParams(c))
		}
	}
	// Sky is the terminal's own background, never a painted one.
	if !strings.Contains(frame, ";49m") && !strings.Contains(frame, "[49m") {
		t.Error("frame never returns to the default background for open sky")
	}
	// The palette is static: theme changes do not reach it.
	before := frame
	refreshSpecANSI()
	if after := v.Render(); after != before {
		t.Error("re-rendering after a theme refresh changed the frame")
	}
}

func duckPondRGBParams(c uint8) string {
	return strings.TrimPrefix(duckPondFG[c], "38;")
}

func TestDuckPondWaterFollowsTheMusic(t *testing.T) {
	envelope := func(level float64) (swell, rip float64) {
		v, d := newDuckPondVisualizer(t, 80, 7)
		tickDuckPond(v, time.Unix(1, 0), 60, scaledDuckPondBands(level))
		return d.swell, d.rip
	}
	loudSwell, loudRip := envelope(1)
	quietSwell, quietRip := envelope(0.55)
	silentSwell, silentRip := envelope(0)
	if !(loudSwell > quietSwell && quietSwell > silentSwell) || !(loudRip > quietRip && quietRip >= silentRip) {
		t.Fatalf("swell/ripple loud %.3f/%.3f, quiet %.3f/%.3f, silent %.3f/%.3f; want louder to move more",
			loudSwell, loudRip, quietSwell, quietRip, silentSwell, silentRip)
	}
	if silentSwell != 0 || silentRip != 0 {
		t.Fatalf("silence left swell %.3f, ripple %.3f; want still water", silentSwell, silentRip)
	}

	// Music moves the picture from frame to frame; silence holds it still.
	frames := func(bands []float64) (a, b string) {
		v, _ := newDuckPondVisualizer(t, 80, 7)
		now := tickDuckPond(v, time.Unix(1, 0), 40, bands)
		a = v.Render()
		tickDuckPond(v, now, 3, bands)
		return a, v.Render()
	}
	if a, b := frames(duckPondBands); a == b {
		t.Error("playing music: the water did not move between frames")
	}
	if a, b := frames(scaledDuckPondBands(0)); a != b {
		t.Error("playing silence: the water kept moving")
	}
}

// Pausing eases the pond to rest through the visualizer's paused path, then
// reports it settled so the model can drop to the idle cadence, and the
// settled frame is still.
func TestDuckPondSettlesWhenPaused(t *testing.T) {
	v, d := newDuckPondVisualizer(t, 80, 7)
	now := tickDuckPond(v, time.Unix(1, 0), 40, duckPondBands)
	paused := func(now time.Time) VisTickContext {
		return VisTickContext{Now: now, Paused: true, Analyze: func(spec VisAnalysisSpec) []float64 {
			return v.Analyze(nil, spec) // what the model feeds a paused player
		}}
	}
	if !v.PausedDecayPending(paused(now)) {
		t.Fatal("a pond moving with music reported itself settled at pause")
	}
	settled := false
	for range 400 {
		now = now.Add(TickFast)
		v.Tick(paused(now))
		if !v.PausedDecayPending(paused(now)) {
			settled = true
			break
		}
	}
	if !settled {
		t.Fatalf("pond still settling after 20 s paused (swell %.4f, ripple %.4f, glint %.4f)", d.swell, d.rip, d.glint)
	}
	if v.TickInterval(paused(now)) != TickSlow {
		t.Errorf("settled pond asks for %v, want %v", v.TickInterval(paused(now)), TickSlow)
	}
	rest := v.Render()
	for range 5 {
		now = now.Add(TickFast)
		v.Tick(paused(now))
	}
	if v.Render() != rest {
		t.Error("settled paused frame changed")
	}
}

func TestDuckPondOverlayAndModeSwitchLifecycle(t *testing.T) {
	v, d := newDuckPondVisualizer(t, 80, 7)
	now := tickDuckPond(v, time.Unix(1, 0), 30, duckPondBands)
	clock, swell := d.t, d.swell

	// An overlay freezes the pond: no time passes and nothing is analysed.
	analysed := false
	for range 5 {
		now = now.Add(TickFast)
		v.Tick(VisTickContext{Now: now, Playing: true, OverlayActive: true, Analyze: func(VisAnalysisSpec) []float64 {
			analysed = true
			return nil
		}})
	}
	if d.t != clock || d.swell != swell || analysed {
		t.Fatalf("overlay advanced the pond: clock %.2f->%.2f, swell %.3f->%.3f, analysed %t", clock, d.t, swell, d.swell, analysed)
	}
	// Coming back after a long overlay steps one frame, not the gap.
	now = now.Add(time.Minute)
	v.Tick(playingCtx(now, duckPondBands))
	if step := d.t - clock; step <= 0 || step > duckPondMaxStep+1e-9 {
		t.Fatalf("first tick after the overlay advanced %.3f s", step)
	}

	// Leaving the mode and coming back starts a fresh, calm pond.
	v.Mode = VisBars
	v.Tick(playingCtx(now.Add(TickFast), duckPondBands))
	v.Mode = VisDuckPond
	v.syncDriverMode()
	if d.t != 0 || d.swell != 0 || d.rip != 0 || d.glint != 0 {
		t.Fatalf("re-entered pond kept state: clock %.2f swell %.3f ripple %.3f glint %.3f", d.t, d.swell, d.rip, d.glint)
	}
}

func TestDuckPondBlinksOnlyWhilePlaying(t *testing.T) {
	v, d := newDuckPondVisualizer(t, 80, 14)
	d.t = duckPondBlinkPeriod - duckPondBlinkLength/2
	d.playing = true
	v.Render()
	if slices.Contains(d.pix, dpEye) {
		t.Error("eye open mid-blink while playing")
	}
	d.playing = false
	v.Render()
	if !slices.Contains(d.pix, dpEye) {
		t.Error("eye closed while not playing; a paused pond must hold still")
	}
	d.playing, d.t = true, 1
	v.Render()
	if !slices.Contains(d.pix, dpEye) {
		t.Error("eye closed outside the blink")
	}
}

func BenchmarkDuckPond80x7(b *testing.B) {
	v := NewVisualizer(44100)
	v.Mode = VisDuckPond
	v.Cols, v.Rows = 80, 7
	ctx := playingCtx(time.Time{}, duckPondBands)
	b.ReportAllocs()
	for b.Loop() {
		v.Tick(ctx)
		_ = v.Render()
	}
}
