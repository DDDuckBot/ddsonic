package mediactl

import (
	"math"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/playback"
	"github.com/bjarneo/cliamp/player"
)

// MPRIS Volume (Homeward §8) is the amplitude of the level relative to the
// +6 dB ceiling: 1.0 is +6 dB, 0.5 about 0 dB. It covers the player's whole
// fixed range, so every level from the -50 dB floor reads above 0, and 0
// is mute alone. The level is ddsonic's own gain, never the system mixer.

// mprisVolume is the Volume MPRIS reports: 0 while muted (#274), the level
// otherwise.
func mprisVolume(state playback.State) float64 {
	if state.Muted {
		return 0
	}
	return dbToLinear(state.VolumeDB)
}

// dbToLinear maps a level, clamped to the fixed range, to its Volume.
func dbToLinear(db float64) float64 {
	db = max(min(db, player.MaxVolume), player.MinVolume)
	if db == player.MaxVolume {
		return 1
	}
	return math.Pow(10, (db-player.MaxVolume)/20)
}

// linearToDb maps a positive Volume to its level, clamped to the fixed
// range: the least positive Volume is the floor, never silence.
func linearToDb(v float64) float64 {
	if v >= 1 {
		return player.MaxVolume
	}
	return max(20*math.Log10(v)+player.MaxVolume, player.MinVolume)
}

// noWrite is no Volume write waiting to be published: NaN, which equals
// no Volume.
var noWrite = math.Float64bits(math.NaN())

// writtenVolume is the Volume the command from volumeWrite reads as once
// the model applies it: 0 for mute, the level's own Volume otherwise.
func writtenVolume(msg tea.Msg) float64 {
	if sv, ok := msg.(playback.SetVolumeMsg); ok {
		return dbToLinear(sv.VolumeDB)
	}
	return 0
}

// volumeWrite is the command for a Volume a client sets: 0 or below mutes
// and keeps the level (the MPRIS spec treats below 0 as 0), a positive
// Volume sets its level, which unmutes. NaN is no volume and changes
// nothing.
func volumeWrite(v float64) (tea.Msg, bool) {
	switch {
	case math.IsNaN(v):
		return nil, false
	case v <= 0:
		return playback.MuteMsg{}, true
	}
	return playback.SetVolumeMsg{VolumeDB: linearToDb(v)}, true
}
