package player

import "time"

// FinishedTrack is what a valid gapless transition captured of the track it
// left: its source, how far it played and how it ended. ddsonic (#330)
type FinishedTrack struct {
	Path     string        // the outgoing pipeline's source path
	Elapsed  time.Duration // decoder position when it stopped producing audio
	Duration time.Duration // its real duration, else the metadata hint; 0 when unknown
	Err      error         // the decoder's terminal error; nil for a clean end
}

// gaplessAdvance is a transition waiting for GaplessAdvanced: the track it
// finished, and the playback request (playGen) it continued.
type gaplessAdvance struct {
	finished   FinishedTrack
	generation uint64
}

// finished reads how tp ended. Called by the transition on the audio thread,
// before tp is closed, so the decoder still holds its position and error.
func (tp *trackPipeline) finished() FinishedTrack {
	f := FinishedTrack{Path: tp.path}
	// Duration as before #330: the decoder's real length, else the hint.
	if n := tp.decoder.Len(); n > 0 && tp.format.SampleRate != 0 {
		f.Duration = tp.format.SampleRate.D(n)
	} else {
		f.Duration = tp.knownDuration
	}
	// Position and error as Player.Position and Player.StreamErr read them.
	if tp.livePrefetch != nil {
		f.Elapsed = tp.livePrefetch.Position()
		f.Err = tp.livePrefetch.Err()
	} else {
		if tp.format.SampleRate != 0 {
			f.Elapsed = tp.format.SampleRate.D(tp.decoder.Position())
		}
		f.Err = tp.decoder.Err()
	}
	return f
}
