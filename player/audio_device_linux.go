//go:build linux

package player

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

// ListAudioDevices returns available output sinks via pactl.
// Works on PulseAudio and PipeWire (via pipewire-pulse).
func ListAudioDevices() ([]AudioDevice, error) {
	defaultSink := ""
	if out, err := exec.Command("pactl", "get-default-sink").Output(); err == nil {
		defaultSink = strings.TrimSpace(string(out))
	}

	out, err := exec.Command("pactl", "list", "sinks").Output()
	if err != nil {
		return nil, fmt.Errorf("pactl: %w (is PulseAudio/PipeWire running?)", err)
	}

	var devices []AudioDevice
	var cur *AudioDevice

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Sink #") {
			idx, _ := strconv.Atoi(strings.TrimPrefix(line, "Sink #"))
			devices = append(devices, AudioDevice{Index: idx})
			cur = &devices[len(devices)-1]
		} else if cur != nil {
			if key, val, ok := strings.Cut(line, ": "); ok {
				switch key {
				case "Name":
					cur.Name = val
					cur.Active = val == defaultSink
				case "Description":
					cur.Description = val
				}
			}
		}
	}

	return devices, nil
}

// PrepareAudioDevice sets PIPEWIRE_NODE so the PipeWire ALSA plugin
// routes this process's audio to the named device.
// Must be called before player.New(). Returns a cleanup that restores the env.
func PrepareAudioDevice(device string) func() {
	prev, hadPrev := os.LookupEnv("PIPEWIRE_NODE")
	os.Setenv("PIPEWIRE_NODE", device)
	return func() {
		if hadPrev {
			os.Setenv("PIPEWIRE_NODE", prev)
		} else {
			os.Unsetenv("PIPEWIRE_NODE")
		}
	}
}

// SwitchAudioDevice moves this player's audio stream to a different sink.
//
// ddsonic: it never changes the system default sink and never moves another
// application's stream. With no stream of this player to move it changes
// nothing: for a known sink it returns ErrAudioDeviceNotLive, otherwise an
// unknown-device error.
func SwitchAudioDevice(deviceName string) error {
	out, err := exec.Command("pactl", "list", "sink-inputs").Output()
	if err != nil {
		return fmt.Errorf("pactl: %w", err)
	}

	idxs := ownSinkInputs(string(out), strconv.Itoa(os.Getpid()))
	if len(idxs) == 0 {
		return notLive(deviceName)
	}
	for _, idx := range idxs {
		cmd := exec.Command("pactl", "move-sink-input", strconv.Itoa(idx), deviceName)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("move-sink-input: %s (%w)", strings.TrimSpace(string(out)), err)
		}
	}
	return nil
}

// notLive is the result when no stream of this player can be moved.
func notLive(deviceName string) error {
	devices, err := ListAudioDevices()
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.Name == deviceName {
			return fmt.Errorf("%s: %w", deviceName, ErrAudioDeviceNotLive)
		}
	}
	return fmt.Errorf("no output device named %q", deviceName)
}

// ownSinkInputs returns the indexes of this player's sink-inputs in a
// `pactl list sink-inputs` listing.
//
// ddsonic: a stream is this player's when its application.process.id is this
// process. Upstream also took the first stream whose binary or name merely
// mentioned the player, which could be another running instance or another
// application. A stream without a process id is taken only when it names this
// player exactly and is the only such stream; with several, which one is ours
// is unknown, so none is moved.
func ownSinkInputs(listing, pidStr string) []int {
	type entry struct {
		idx   int
		props map[string]string
	}
	var entries []entry
	for _, line := range strings.Split(listing, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "Sink Input #"); ok {
			idx, err := strconv.Atoi(rest)
			if err != nil {
				idx = -1
			}
			entries = append(entries, entry{idx: idx, props: map[string]string{}})
			continue
		}
		if len(entries) == 0 {
			continue
		}
		if key, val, ok := strings.Cut(line, "="); ok {
			entries[len(entries)-1].props[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(val), `"`)
		}
	}

	client := appmeta.ClientName()
	var byPID, byName []int
	for _, e := range entries {
		if e.idx < 0 {
			continue
		}
		pid, hasPID := e.props["application.process.id"]
		switch {
		case hasPID:
			if pid == pidStr {
				byPID = append(byPID, e.idx)
			}
		case strings.EqualFold(e.props["application.process.binary"], client),
			strings.EqualFold(e.props["application.name"], client),
			strings.EqualFold(e.props["application.name"], "ALSA plug-in ["+client+"]"):
			byName = append(byName, e.idx)
		}
	}
	if len(byPID) > 0 {
		return byPID
	}
	if len(byName) == 1 {
		return byName
	}
	return nil
}
