package model

import (
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// gaplessFailure is the error a gapless transition shows for the track it
// finished, or nil when that track ended cleanly. Any terminal decoder error
// counts, however near the end. The next track is already playing, so the
// error names the track it belongs to, shown short (lateFailure). ddsonic (#330)
func gaplessFailure(track playlist.Track, finished player.FinishedTrack) error {
	if finished.Err == nil {
		return nil
	}
	return lateFailure(track, finished.Err)
}
