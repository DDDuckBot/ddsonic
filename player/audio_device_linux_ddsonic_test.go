//go:build linux

package player

import (
	"errors"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/fakepactl"
)

// anotherInstance is a second ddsonic process's stream; lookalike merely
// mentions ddsonic in its name. Neither is this process's.
var (
	anotherInstance = fakepactl.SinkInput(8, "application.name", "ALSA plug-in [ddsonic]",
		"application.process.id", "424242", "application.process.binary", "ddsonic")
	lookalike = fakepactl.SinkInput(9, "application.name", "ddsonic-visualizer helper",
		"application.process.id", "424243", "application.process.binary", "helper")
)

func assertNoSystemChange(t *testing.T, f *fakepactl.Fake) {
	t.Helper()
	if c := f.SystemChanges(); len(c) != 0 {
		t.Fatalf("changed the system audio configuration: %q (all calls %q)", c, f.Calls())
	}
}

func TestSwitchWithoutOwnStreamNeverChangesTheSystemDefault(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7), fakepactl.Sinks)

	err := SwitchAudioDevice("headphones")

	assertNoSystemChange(t, f)
	if m := f.Moves(); len(m) != 0 {
		t.Fatalf("moved another application's stream: %q", m)
	}
	if !errors.Is(err, ErrAudioDeviceNotLive) {
		t.Fatalf("SwitchAudioDevice = %v, want ErrAudioDeviceNotLive", err)
	}
}

func TestSwitchMovesOnlyThisProcessStream(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7)+anotherInstance+lookalike+fakepactl.OwnStream(12), fakepactl.Sinks)

	if err := SwitchAudioDevice("headphones"); err != nil {
		t.Fatalf("SwitchAudioDevice = %v, want nil", err)
	}
	assertNoSystemChange(t, f)
	if m := f.Moves(); len(m) != 1 || m[0] != "move-sink-input 12 headphones" {
		t.Fatalf("moves = %q, want only this process's stream 12", m)
	}
}

func TestSwitchDoesNotMoveAnotherInstanceWhenThisOneHasNoStream(t *testing.T) {
	f := fakepactl.Install(t, anotherInstance+lookalike, fakepactl.Sinks)

	err := SwitchAudioDevice("headphones")

	assertNoSystemChange(t, f)
	if m := f.Moves(); len(m) != 0 {
		t.Fatalf("moves = %q, want none", m)
	}
	if !errors.Is(err, ErrAudioDeviceNotLive) {
		t.Fatalf("SwitchAudioDevice = %v, want ErrAudioDeviceNotLive", err)
	}
}

func TestSwitchWithoutPIDMovesOnlyAnUnambiguousStream(t *testing.T) {
	noPID := func(idx int) string {
		return fakepactl.SinkInput(idx, "application.name", "ALSA plug-in [ddsonic]", "application.process.binary", "ddsonic")
	}
	f := fakepactl.Install(t, fakepactl.OtherApp(7)+noPID(20), fakepactl.Sinks)
	if err := SwitchAudioDevice("headphones"); err != nil {
		t.Fatalf("one pid-less stream: SwitchAudioDevice = %v, want nil", err)
	}
	if m := f.Moves(); len(m) != 1 || m[0] != "move-sink-input 20 headphones" {
		t.Fatalf("one pid-less stream: moves = %q, want stream 20", m)
	}

	f = fakepactl.Install(t, noPID(20)+noPID(21), fakepactl.Sinks)
	err := SwitchAudioDevice("headphones")
	if m := f.Moves(); len(m) != 0 {
		t.Fatalf("two pid-less streams: moves = %q, want none", m)
	}
	if !errors.Is(err, ErrAudioDeviceNotLive) {
		t.Fatalf("two pid-less streams: SwitchAudioDevice = %v, want ErrAudioDeviceNotLive", err)
	}
}

func TestSwitchWithoutStreamToUnknownDeviceIsNotADormantChoice(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7), fakepactl.Sinks)

	err := SwitchAudioDevice("no-such-sink")

	assertNoSystemChange(t, f)
	if err == nil || errors.Is(err, ErrAudioDeviceNotLive) || !strings.Contains(err.Error(), "no-such-sink") {
		t.Fatalf("SwitchAudioDevice = %v, want an unknown-device error naming it", err)
	}
}
