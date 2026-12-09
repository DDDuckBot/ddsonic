package main

// Homeward §8: the headless daemon serves MPRIS too. Volume 0 mutes and
// keeps the level; a level unmutes, stored before the release; the state
// MPRIS reads says muted.

import (
	"fmt"
	"testing"

	"github.com/bjarneo/cliamp/internal/playback"
)

// muteOrderEngine records the daemon's volume and mute stores, in order.
type muteOrderEngine struct {
	*daemonV2Engine
	muted bool
	ops   []string
}

func (e *muteOrderEngine) SetVolume(db float64) {
	e.daemonV2Engine.SetVolume(db)
	e.ops = append(e.ops, fmt.Sprintf("volume %v", db))
}
func (e *muteOrderEngine) SetMuted(on bool) {
	e.muted = on
	e.ops = append(e.ops, fmt.Sprintf("muted %v", on))
}
func (e *muteOrderEngine) Muted() bool { return e.muted }

func TestDaemonMPRISMuteAndLevel(t *testing.T) {
	d, base := newDaemonV2TestDaemon()
	e := &muteOrderEngine{daemonV2Engine: base}
	d.player = e

	d.handleMessage(playback.MuteMsg{})
	if st := d.snapshotState(); !e.muted || base.volume != -6 || !st.Muted || st.VolumeDB != -6 {
		t.Fatalf("Volume 0: muted %v at %v, state %+v; want muted at -6", e.muted, base.volume, st)
	}

	e.ops = nil
	d.handleMessage(playback.SetVolumeMsg{VolumeDB: -50})
	if got := fmt.Sprint(e.ops); got != "[volume -50 muted false]" {
		t.Errorf("a level while muted stores %s, want the volume, then the release", got)
	}
	if st := d.snapshotState(); e.muted || st.Muted || st.VolumeDB != -50 {
		t.Errorf("after the level: muted %v, state %+v; want unmuted at -50", e.muted, st)
	}
}

// The daemon's test engines keep a mute, as the player does: snapshotState
// reads it on every tick.
func (e *daemonV2Engine) SetMuted(on bool) { e.muted = on }
func (e *daemonV2Engine) Muted() bool      { return e.muted }

func (e *daemonPlaybackFake) SetMuted(on bool) { e.muted = on }
func (e *daemonPlaybackFake) Muted() bool      { return e.muted }
