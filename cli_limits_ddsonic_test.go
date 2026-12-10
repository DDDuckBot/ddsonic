package main

// ddsonic (#274 §10.7, Omakase III; §12, Omakase V): the volume range is
// refused outside, not clamped. -50 to +6 dB is the player's fixed range
// (volume_min is retired), so the command line refuses anything outside it
// before it sends or starts anything.

import (
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/ui"
)

func TestVolumeOutsideTheRangeIsRefused(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	for _, arg := range []string{"6.01", "6.5", "12", "1e1", "+7", "-50.01", "-51", "-100", "-1e3"} {
		_, err := runSoundsCLI(t, "volume", arg)
		if err == nil || !strings.Contains(err.Error(), "-50") || !strings.Contains(err.Error(), "+6") || !strings.Contains(err.Error(), arg) {
			t.Errorf("volume %s = %v, want a refusal naming -50, +6 and the value", arg, err)
		}
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// The range's ends and values within it reach the player.
func TestVolumeWithinTheRangeIsSent(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	for _, tc := range []struct{ arg, sent string }{
		{"6", `volume {"value":6}`},
		{"+6", `volume {"value":6}`},
		{"-6", `volume {"value":-6}`},
		{"-50", `volume {"value":-50}`},
	} {
		p.reset()
		if _, err := runSoundsCLI(t, "volume", tc.arg); err != nil {
			t.Fatalf("volume %s: %v", tc.arg, err)
		}
		if got := p.requests(); !slices.Equal(got, []string{tc.sent}) {
			t.Errorf("volume %s sent %q, want %s", tc.arg, got, tc.sent)
		}
	}
}

// --volume outside the range is refused before anything starts (the start
// action returns overridesFromFlags' error before run), whatever config.toml
// says: the retired volume_min no longer moves the floor. The ends and cuts
// within the range are start values.
func TestStartVolumeOutsideTheRangeIsRefused(t *testing.T) {
	for _, args := range [][]string{{"--volume", "6.5"}, {"--volume", "12"}, {"--volume=1e1"}, {"--volume", "NaN"}, {"--volume", "-50.5"}, {"--volume=-60"}, {"--volume=-Inf"}} {
		_, _, err := startOverrides(t, args...)
		if err == nil || !strings.Contains(err.Error(), "--volume") || !strings.Contains(err.Error(), "-50") || !strings.Contains(err.Error(), "+6") {
			t.Errorf("%q = %v, want a refusal naming --volume, -50 and +6", args, err)
		}
	}
	for _, tc := range []struct {
		arg  string
		want float64
	}{{"6", 6}, {"-5", -5}, {"-50", -50}} {
		ov, _, err := startOverrides(t, "--volume", tc.arg)
		if err != nil || ov.Volume == nil || *ov.Volume != tc.want {
			t.Errorf("--volume %s = %v, %v; want %v as the start volume", tc.arg, ov.Volume, err, tc.want)
		}
	}
}

// An unknown visualizer is refused with the names vis takes, before
// anything is sent; the player matches the same names (ui.StringToVisModeExact).
func TestVisRefusesAnUnknownNameLocally(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	for _, arg := range []string{"bogus", "Logo", "bars2"} {
		_, err := runSoundsCLI(t, "vis", arg)
		if err == nil || !strings.Contains(err.Error(), "vis list") || !strings.Contains(err.Error(), arg) || !strings.Contains(err.Error(), "Bars") {
			t.Errorf("vis %s = %v, want a refusal naming the value, Bars and vis list", arg, err)
		}
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// next and every name the player offers still reach it, in any case.
func TestVisSendsKnownNames(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, map[string]string{"vis": `{"ok":true,"visualizer":"Bars"}`})
	args := []string{"next", "NEXT", "bars", "BARS"}
	args = append(args, ui.PublicVisModeNames()...)
	for _, arg := range args {
		p.reset()
		if _, err := runSoundsCLI(t, "vis", arg); err != nil {
			t.Errorf("vis %s: %v", arg, err)
			continue
		}
		if got := p.requests(); len(got) != 1 || !strings.HasPrefix(got[0], "vis ") {
			t.Errorf("vis %s sent %q", arg, got)
		}
	}
}
