//go:build linux

package model

import (
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/fakepactl"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
)

// The device switch paths run the real SwitchAudioDevice against a fake
// pactl. With no ddsonic stream to move they must fail truthfully: no system
// default change, no other stream moved, no live success and no saved choice.

func newDeviceTestModel(saver ConfigSaver) Model {
	return New(&playbackFakeEngine{}, playlist.New(), nil, "", nil, nil, saver)
}

func assertUntouched(t *testing.T, f *fakepactl.Fake, saver *recordingConfigSaver) {
	t.Helper()
	if c := f.SystemChanges(); len(c) != 0 {
		t.Fatalf("changed the system audio configuration: %q", c)
	}
	if m := f.Moves(); len(m) != 0 {
		t.Fatalf("moved a stream that is not this player's: %q", m)
	}
	if v, ok := saver.values["audio_device"]; ok {
		t.Fatalf("saved audio_device = %q for a switch that did not happen", v)
	}
}

func TestIPCDeviceSwitchWithoutOwnStreamFailsTruthfully(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7), fakepactl.Sinks)
	saver := &recordingConfigSaver{}
	m := newDeviceTestModel(saver)
	reply := make(chan ipc.Response, 1)

	m.Update(ipc.DeviceMsg{Name: "headphones", Reply: reply})

	resp := <-reply
	assertUntouched(t, f, saver)
	if resp.OK || !strings.Contains(resp.Error, "no ddsonic audio stream") {
		t.Fatalf("reply = %+v, want a failure saying no ddsonic stream was moved", resp)
	}
}

func TestIPCDeviceSwitchStillMovesOwnStream(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7)+fakepactl.OwnStream(12), fakepactl.Sinks)
	saver := &recordingConfigSaver{}
	m := newDeviceTestModel(saver)
	reply := make(chan ipc.Response, 1)

	m.Update(ipc.DeviceMsg{Name: "headphones", Reply: reply})

	resp := <-reply
	if !resp.OK || resp.Device != "headphones" {
		t.Fatalf("reply = %+v, want OK for headphones", resp)
	}
	if mv := f.Moves(); len(mv) != 1 || mv[0] != "move-sink-input 12 headphones" {
		t.Fatalf("moves = %q, want this player's stream only", mv)
	}
	if got := saver.values["audio_device"]; got != "headphones" {
		t.Fatalf("saved audio_device = %q, want headphones", got)
	}
}

func TestPickerDeviceSwitchWithoutOwnStreamFailsTruthfully(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7), fakepactl.Sinks)
	saver := &recordingConfigSaver{}
	m := newDeviceTestModel(saver)

	next, _ := m.Update(switchDeviceCmd("headphones")())

	assertUntouched(t, f, saver)
	text := next.(Model).status.text
	if !strings.HasPrefix(text, "Switch failed") || !strings.Contains(text, "no ddsonic audio stream") {
		t.Fatalf("status = %q, want a switch failure naming the missing stream", text)
	}
}

func TestV2DeviceSwitchWithoutOwnStreamFailsTruthfully(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7), fakepactl.Sinks)
	saver := &recordingConfigSaver{}
	m := newDeviceTestModel(saver)

	msg := m.handleV2Device(nil, "", ipc.Request{Name: "headphones"})().(ipcV2ResponseMsg)

	assertUntouched(t, f, saver)
	if msg.Response.OK || !strings.Contains(msg.Response.Error, "no ddsonic audio stream") {
		t.Fatalf("response = %+v, want a failure saying no ddsonic stream was moved", msg.Response)
	}
}
