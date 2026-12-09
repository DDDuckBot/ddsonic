package ui

import (
	"strings"
	"testing"
	"time"
)

// spectrumCtx answers each analysis with as many loud bands as the spec asks
// for, so the band count follows the active driver like the real analyzer.
func spectrumCtx(now time.Time) VisTickContext {
	return VisTickContext{Now: now, Playing: true, Analyze: func(spec VisAnalysisSpec) []float64 {
		bands := make([]float64, spec.BandCount)
		for i := range bands {
			bands[i] = 0.9
		}
		return bands
	}}
}

// Cycling ClassicPeak (64 bands, its own analysis clock) -> Wave (raw samples:
// stamps the shared analysis clock but keeps the 64-band slice) -> Mosaic within
// one analysis interval leaves the longer slice in place for Mosaic's first
// tick. The next analysis delivers Mosaic's own, shorter slice, and Mosaic
// must keep rendering.
func TestMosaicSurvivesFewerBandsAfterSwitchingBeforeAnalysisIsDue(t *testing.T) {
	v := NewVisualizer(44100)
	v.Rows = DefaultVisRows
	v.Mode = VisClassicPeak
	start := time.Unix(1_700_000_000, 0)
	v.Tick(spectrumCtx(start))
	if got := len(v.SmoothedBands()); got <= DefaultSpectrumBands {
		t.Fatalf("ClassicPeak analyzed %d bands; the regression needs more than Mosaic's %d", got, DefaultSpectrumBands)
	}

	v.Mode = VisWave
	v.Tick(spectrumCtx(start.Add(TickAnim)))
	v.Mode = VisMosaic
	v.Tick(spectrumCtx(start.Add(2 * TickAnim))) // analysis not due: stale, longer slice
	if got := len(v.SmoothedBands()); got <= DefaultSpectrumBands {
		t.Fatalf("Mosaic's first tick saw %d bands; the regression needs the stale longer slice", got)
	}
	v.Render()
	v.Tick(spectrumCtx(start.Add(TickAnim + TickAnalyze))) // analysis due: Mosaic's 10 bands
	if got := len(v.SmoothedBands()); got != DefaultSpectrumBands {
		t.Fatalf("Mosaic analyzed %d bands, want %d", got, DefaultSpectrumBands)
	}

	out := v.Render()
	if lines := strings.Count(out, "\n") + 1; lines != v.Rows {
		t.Fatalf("Mosaic rendered %d lines, want %d", lines, v.Rows)
	}
	if !strings.ContainsAny(out, "░▒▓█") {
		t.Fatalf("loud Mosaic frame lit no tiles:\n%s", out)
	}
}
