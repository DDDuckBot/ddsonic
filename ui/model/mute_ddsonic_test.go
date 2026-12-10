package model

// ddsonic (#274 §12): M mutes and unmutes from every screen where it is not
// text; a volume command from the user unmutes and applies; nothing else
// unmutes; the volume indicator reads VOL [Muted] while muted.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/internal/playback"
)

// muteRig is a library model on the sleep engine, which keeps a volume.
func muteRig(t *testing.T) *sleepRig {
	t.Helper()
	return rigFor(t, newLibraryModel(testLibraryRoot()), 0)
}

func TestMuteKeyTogglesOnEveryScreen(t *testing.T) {
	r := muteRig(t)
	toggle := func(where string) {
		t.Helper()
		r.key("M")
		if !r.e.Muted() || r.e.volume != -7 {
			t.Fatalf("%s: M → muted %v, volume %v; want muted at -7", where, r.e.Muted(), r.e.volume)
		}
		r.key("M")
		if r.e.Muted() || r.e.volume != -7 {
			t.Fatalf("%s: M again → muted %v, volume %v; want unmuted at -7", where, r.e.Muted(), r.e.volume)
		}
	}
	toggle("library")
	r.key("tab")
	if r.m.activeScreen() != screenMain {
		t.Fatal("tab did not open the queue")
	}
	toggle("queue")
	r.key("tab")
	r.m.fullVis = true
	toggle("full visualizer")
	if !r.m.fullVis {
		t.Fatal("M left the full visualizer")
	}
}

// Where M is text, it stays text.
func TestMuteKeyIsTextWhereTyping(t *testing.T) {
	m, _ := newSearchModel(t)
	r := rigFor(t, m, 0)
	r.m = libEnter(t, r.m, "Search") // #329: Search opens from its row only
	r.key("M")
	if sl, ok := r.m.libSearchLevel(); !ok || sl.Query() != "M" || r.e.Muted() {
		t.Errorf("M in the search input: muted %v, want the query M", r.e.Muted())
	}
}

// Homeward §7: while muted, + unmutes at the -50 dB floor, - stays muted
// and keeps the pre-mute level, M restores that level; afterwards the
// volume keys step as usual. The sleep fade, its cancel and the timer
// never unmute.
func TestVolumeKeysWhileMuted(t *testing.T) {
	for _, tc := range []struct {
		keys      []string
		wantMuted bool
		want      float64
	}{
		{[]string{"+"}, false, -50},
		{[]string{"="}, false, -50},
		{[]string{"+", "+"}, false, -49},
		{[]string{"-"}, true, -7},
		{[]string{"-", "-", "-"}, true, -7},
		{[]string{"-", "M"}, false, -7},
		{[]string{"-", "+"}, false, -50},
		{[]string{"+", "M", "M"}, false, -50},
		{[]string{"M"}, false, -7},
		{[]string{"M", "-"}, false, -8},
	} {
		r := muteRig(t)
		r.key("M")
		for _, k := range tc.keys {
			r.key(k)
		}
		if r.e.Muted() != tc.wantMuted || r.e.volume != tc.want {
			t.Errorf("muted, then %q: muted %v, volume %v; want muted %v at %v", tc.keys, r.e.Muted(), r.e.volume, tc.wantMuted, tc.want)
		}
	}

	r := newSleepRig(t, 30*time.Second)
	r.key("M")
	r.fading()
	r.tick(15 * time.Minute)
	r.press(1)
	if !r.e.Muted() || r.e.setVolumeCalls != 0 {
		t.Errorf("sleep: muted %v, SetVolume calls %d; want muted, none", r.e.Muted(), r.e.setVolumeCalls)
	}
}

// The remote volume commands are the user's too: MPRIS and IPC unmute and
// apply. IPC reports the level, as before.
func TestRemoteVolumeUnmutes(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  func(t *testing.T) any
		want float64
	}{
		{"MPRIS", func(*testing.T) any { return playback.SetVolumeMsg{VolumeDB: -12} }, -12},
		{"IPC set", func(t *testing.T) any { return v2(t, "player.volume.set", `{"value":-3}`) }, -3},
		{"IPC adjust", func(t *testing.T) any { return v2(t, "player.volume.adjust", `{"value":2}`) }, -5},
	} {
		r := muteRig(t)
		r.key("M")
		r.send(tc.msg(t))
		if r.e.Muted() || r.e.volume != tc.want {
			t.Errorf("%s while muted: muted %v, volume %v; want unmuted at %v", tc.name, r.e.Muted(), r.e.volume, tc.want)
		}
	}
}

// Every volume readout shows VOL [Muted] in place of the level while
// muted, and the level again once unmuted.
func TestVolumeIndicatorShowsMuted(t *testing.T) {
	r := muteRig(t)
	m := &r.m
	readouts := map[string]func() string{
		"controls":       m.renderControls,
		"compact":        m.renderCompactControls,
		"source, volume": m.renderSourceVolume,
		"settings pane":  func() string { return m.settingsVolume(60) },
	}
	r.key("M")
	for name, render := range readouts {
		got := ansi.Strip(render())
		if !strings.Contains(got, "VOL [Muted]") || strings.Contains(got, "dB") {
			t.Errorf("%s muted = %q, want VOL [Muted] and no level", name, got)
		}
	}
	r.key("M")
	for name, render := range readouts {
		got := ansi.Strip(render())
		if strings.Contains(got, "Muted") || !strings.Contains(got, "-7dB") {
			t.Errorf("%s unmuted = %q, want the -7dB level", name, got)
		}
	}
}

// The keymap names M as Mute; the retired NetEase shortcut is gone, and
// the library's key tables pass M where they pass the volume.
func TestMuteKeyIsListed(t *testing.T) {
	var mute bool
	for _, c := range commandRegistry {
		for _, k := range c.Keys {
			if k == "M" {
				mute = mute || c.Label == "Mute"
				if strings.Contains(c.Label, "NetEase") {
					t.Errorf("M still opens NetEase: %+v", c)
				}
			}
		}
	}
	if !mute {
		t.Error("the keymap does not list M as Mute")
	}
	if !libraryPassthroughKeys["M"] {
		t.Error("the library views do not pass M")
	}
	if providerKeyForShortcut("M") != "" {
		t.Error("M still switches to NetEase")
	}
}

// orderEngine records the order of the volume and mute stores.
type orderEngine struct {
	*sleepEngine
	ops []string
}

func (e *orderEngine) SetVolume(db float64) {
	e.sleepEngine.SetVolume(db)
	e.ops = append(e.ops, fmt.Sprintf("volume %v", e.volume))
}
func (e *orderEngine) SetMuted(on bool) {
	e.sleepEngine.SetMuted(on)
	e.ops = append(e.ops, fmt.Sprintf("muted %v", on))
}

// A user volume command while muted stores the new level before it
// releases the mute (N1): the audio thread, which reads the mute first,
// can never pair the release with the old level, so a large drop right
// after a mute never plays a buffer at the old loudness.
func TestUserVolumeStoresTheLevelBeforeTheRelease(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(r *sleepRig)
	}{
		{"key", func(r *sleepRig) { r.key("+") }},
		{"MPRIS", func(r *sleepRig) { r.send(playback.SetVolumeMsg{VolumeDB: -50}) }},
		{"IPC set", func(r *sleepRig) { r.send(v2(t, "player.volume.set", `{"value":-50}`)) }},
		{"IPC adjust", func(r *sleepRig) { r.send(v2(t, "player.volume.adjust", `{"value":-43}`)) }},
	} {
		r := muteRig(t)
		e := &orderEngine{sleepEngine: r.e}
		r.m.player = e
		r.key("M")
		e.ops = nil
		tc.do(r)
		if len(e.ops) != 2 || !strings.HasPrefix(e.ops[0], "volume ") || e.ops[1] != "muted false" {
			t.Errorf("%s while muted: stores %q, want the volume, then muted false", tc.name, e.ops)
		}
	}
}

// Homeward §8: MPRIS Volume 0 mutes and keeps the level, as M does, and a
// positive Volume afterwards unmutes at its own level. Like M, the mute is
// not a command for the sleep timer.
func TestMPRISZeroMutes(t *testing.T) {
	r := muteRig(t)
	r.send(playback.MuteMsg{})
	if !r.e.Muted() || r.e.volume != -7 {
		t.Fatalf("MPRIS 0: muted %v at %v, want muted at -7", r.e.Muted(), r.e.volume)
	}
	r.send(playback.MuteMsg{})
	if !r.e.Muted() || r.e.volume != -7 {
		t.Fatalf("MPRIS 0 again: muted %v at %v, want muted at -7", r.e.Muted(), r.e.volume)
	}
	r.key("M")
	if r.e.Muted() || r.e.volume != -7 {
		t.Fatalf("M after MPRIS 0: muted %v at %v, want the -7 level", r.e.Muted(), r.e.volume)
	}
	r.send(playback.MuteMsg{})
	r.send(playback.SetVolumeMsg{VolumeDB: -30})
	if r.e.Muted() || r.e.volume != -30 {
		t.Fatalf("MPRIS positive after 0: muted %v at %v, want unmuted at -30", r.e.Muted(), r.e.volume)
	}

	s := newSleepRig(t, 30*time.Second)
	s.fading()
	s.send(playback.MuteMsg{})
	if !s.e.Muted() || !s.m.sleep.fading {
		t.Errorf("MPRIS 0 during the fade: muted %v, fading %v; want muted, still fading", s.e.Muted(), s.m.sleep.fading)
	}
}

// Homeward §7: an explicit volume from the command line while muted
// unmutes at that level, whatever the pre-mute level was.
func TestExplicitVolumeWhileMutedUnmutesAtIt(t *testing.T) {
	for _, db := range []float64{-50, -20, 6} {
		r := muteRig(t)
		r.key("M")
		r.key("-") // still muted, the level kept
		r.send(v2(t, "player.volume.set", fmt.Sprintf(`{"value":%v}`, db)))
		if r.e.Muted() || r.e.volume != db {
			t.Errorf("volume %v while muted: muted %v at %v, want unmuted at %v", db, r.e.Muted(), r.e.volume, db)
		}
	}
}
