package player

import "fmt"

// FFmpegError is an FFmpeg run that failed: its exit error and its stderr.
// Its text is the full diagnostic, which echoes FFmpeg's input (a path or a
// URL); a user-facing line says it could not decode, not this text.
// ddsonic (#330)
type FFmpegError struct {
	Err    error  // the process's exit error
	Stderr string // FFmpeg's trimmed stderr, possibly empty
}

func (e *FFmpegError) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("ffmpeg decode: %v", e.Err)
	}
	return fmt.Sprintf("ffmpeg decode: %v: %s", e.Err, e.Stderr)
}

func (e *FFmpegError) Unwrap() error { return e.Err }
