package model

// ddsonic (#274 §12): M mutes and unmutes. Mute is the player's silence in
// the shared volume stage (player.SetMuted); the volume keeps the pre-mute
// level, so unmuting restores it. A volume command from the user unmutes
// (setVolumeByUser); the sleep fade and other internal changes never do.

import (
	"math"

	"github.com/bjarneo/cliamp/player"
)

// toggleMute is M. It is not a sleep-timer command: a fade carries on.
func (m *Model) toggleMute() {
	m.player.SetMuted(!m.player.Muted())
	m.notifyPlayback()
}

// stepVolumeByUser is the + and - keys: a step of db from the level. While
// muted (Homeward §7), + unmutes at the floor, so the release is never
// louder than the quietest level, and - stays muted with the pre-mute
// level kept; M is the way back to that level. Both remain commands for
// the sleep timer.
func (m *Model) stepVolumeByUser(db float64) {
	switch {
	case !m.player.Muted():
		m.setVolumeByUser(m.player.Volume() + db)
	case db > 0:
		m.setVolumeByUser(player.MinVolume)
	default:
		m.sleepCommand()
	}
}

// volMuted is the volume indicator's value while muted, in place of the
// bar and the level: VOL [Muted].
func (m Model) volMuted() (string, bool) {
	if !m.player.Muted() {
		return "", false
	}
	return dimStyle.Render("[") + activeToggle.Render("Muted") + dimStyle.Render("]"), true
}

// visGain is the volume's gain for a visualizer linked to the volume: 0
// while muted, as the output is.
func (m Model) visGain() float64 {
	if m.player.Muted() {
		return 0
	}
	return math.Pow(10, m.player.Volume()/20)
}
