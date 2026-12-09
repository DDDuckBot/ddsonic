package model

// ddsonic (#274): the runtime snapshot names the output device the player
// is using, so "ddsonic device" can answer without changing it: the one it
// started with (config or --device; empty is the system default) and then
// the one a successful switch chose. A failed switch keeps the old one.

import (
	"testing"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
)

func TestRuntimeSnapshotReportsTheOutputDevice(t *testing.T) {
	m := New(&playbackFakeEngine{}, playlist.New(), nil, "", nil, nil, &recordingConfigSaver{})
	if got := m.runtimeSnapshot().Device; got != "" {
		t.Errorf("device before any is set = %q, want the system default (empty)", got)
	}
	m.SetAudioDevice("alsa_output.start")
	if got := m.runtimeSnapshot().Device; got != "alsa_output.start" {
		t.Errorf("device = %q, want the start device", got)
	}

	jobs := ipc.NewJobStore()
	switchTo := func(resp ipc.Response) {
		t.Helper()
		job, err := jobs.Create("device")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := jobs.Start(job.ID); err != nil {
			t.Fatal(err)
		}
		updated, _ := m.Update(ipcV2ResponseMsg{Jobs: jobs, JobID: job.ID, Operation: "device", Response: resp})
		m = updated.(Model)
	}
	switchTo(ipc.Response{OK: true, Device: "alsa_output.other"})
	if got := m.runtimeSnapshot().Device; got != "alsa_output.other" {
		t.Errorf("device after a switch = %q", got)
	}
	switchTo(ipc.Response{OK: false, Error: "pactl: no such sink"})
	if got := m.runtimeSnapshot().Device; got != "alsa_output.other" {
		t.Errorf("device after a failed switch = %q, want it unchanged", got)
	}
	// A listing is not a switch.
	switchTo(ipc.Response{OK: true, Devices: []ipc.DeviceInfo{{Name: "x"}}})
	if got := m.runtimeSnapshot().Device; got != "alsa_output.other" {
		t.Errorf("device after a listing = %q, want it unchanged", got)
	}
}
