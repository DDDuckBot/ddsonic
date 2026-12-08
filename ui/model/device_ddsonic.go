package model

// ddsonic (#274): the output device the player is using, for the runtime
// snapshot, so "ddsonic device" reads it without changing it. It is the
// device the player started with (config.toml's audio_device, or
// --device), then the one each successful switch chose: from the device
// picker, or from IPC. Empty is the system default.

// SetAudioDevice records the device the player started with.
func (m *Model) SetAudioDevice(name string) { m.audioDevice = name }
