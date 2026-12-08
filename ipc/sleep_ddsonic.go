package ipc

// ddsonic: the sleep timer's state in a "sleep" operation's result. The
// field is optional (omitted by every other operation), so clients that
// don't know it are unaffected.

// SleepInfo is the sleep timer: whether it is set, the whole seconds left
// (rounded up; omitted when off), and whether the fade-out is under way.
type SleepInfo struct {
	Active           bool `json:"active"`
	RemainingSeconds int  `json:"remaining_seconds,omitempty"`
	Fading           bool `json:"fading,omitempty"`
}

// SleepMaxMinutes is the longest sleep timer a client can start: a day, the
// limit of the configured presets.
const SleepMaxMinutes = 1440
