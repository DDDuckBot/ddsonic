package main

// ddsonic (#274 §10.7, Omakase III): the volume ceiling is refused, not
// clamped. +6 dB is the player's fixed maximum, so the command line refuses
// anything above it before it sends or starts anything. The floor is the
// running player's volume_min, which a running player does not report, so
// the volume command leaves values below it to the player.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/ui"
)

func TestVolumeAboveTheCeilingIsRefused(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	for _, arg := range []string{"6.01", "6.5", "12", "1e1", "+7"} {
		_, err := runSoundsCLI(t, "volume", arg)
		if err == nil || !strings.Contains(err.Error(), "+6") || !strings.Contains(err.Error(), arg) {
			t.Errorf("volume %s = %v, want a refusal naming +6 and the value", arg, err)
		}
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// +6 itself, cuts, and values below the player's floor still reach the
// player, which holds them within its floor as before.
func TestVolumeUpToTheCeilingIsSent(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	for _, tc := range []struct{ arg, sent string }{
		{"6", `volume {"value":6}`},
		{"+6", `volume {"value":6}`},
		{"-6", `volume {"value":-6}`},
		{"-100", `volume {"value":-100}`},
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

// --volume above the ceiling is refused before anything starts (the start
// action returns overridesFromFlags' error before run); +6 itself and cuts
// are start values as before.
func TestStartVolumeAboveTheCeilingIsRefused(t *testing.T) {
	for _, args := range [][]string{{"--volume", "6.5"}, {"--volume", "12"}, {"--volume=1e1"}, {"--volume", "NaN"}} {
		_, _, err := startOverrides(t, args...)
		if err == nil || !strings.Contains(err.Error(), "--volume") || !strings.Contains(err.Error(), "+6") {
			t.Errorf("%q = %v, want a refusal naming --volume and +6", args, err)
		}
	}
	for _, tc := range []struct {
		arg  string
		want float64
	}{{"6", 6}, {"-5", -5}, {"-60", -60}} {
		ov, _, err := startOverrides(t, "--volume", tc.arg)
		if err != nil || ov.Volume == nil || *ov.Volume != tc.want {
			t.Errorf("--volume %s = %v, %v; want %v as the start volume", tc.arg, ov.Volume, err, tc.want)
		}
	}
}

// --volume below the configured floor is refused once the config is read,
// before the player starts: volume_min from config.toml, -50 without one.
func TestStartVolumeBelowTheFloorIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name, toml string
		volume     float64
		want       string
	}{
		{"the default floor", "", -60, "-50"},
		{"a configured floor", "volume_min = -40\n", -45, "-40"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := shortConfigDir(t)
			if tc.toml != "" {
				if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tc.toml), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			v := tc.volume
			err := run(config.Overrides{Volume: &v}, nil, false, false, soundStart{})
			if err == nil || !strings.Contains(err.Error(), "--volume") || !strings.Contains(err.Error(), "volume_min") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("--volume %v = %v, want a refusal naming --volume and volume_min %s", tc.volume, err, tc.want)
			}
		})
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
