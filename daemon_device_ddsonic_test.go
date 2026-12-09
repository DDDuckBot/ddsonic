//go:build linux

package main

import (
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/fakepactl"
	"github.com/bjarneo/cliamp/ipc"
)

func TestDaemonDeviceSwitchWithoutOwnStreamKeepsCurrentDevice(t *testing.T) {
	f := fakepactl.Install(t, fakepactl.OtherApp(7), fakepactl.Sinks)
	d := &daemon{device: "speakers"}
	reply := make(chan ipc.Response, 1)

	d.handleDevice(ipc.DeviceMsg{Name: "headphones", Reply: reply})

	resp := <-reply
	if c := f.SystemChanges(); len(c) != 0 {
		t.Fatalf("changed the system audio configuration: %q", c)
	}
	if m := f.Moves(); len(m) != 0 {
		t.Fatalf("moved a stream that is not this player's: %q", m)
	}
	if resp.OK || !strings.Contains(resp.Error, "no ddsonic audio stream") {
		t.Fatalf("reply = %+v, want a failure saying no ddsonic stream was moved", resp)
	}
	if d.device != "speakers" {
		t.Fatalf("daemon device = %q, want the current speakers kept", d.device)
	}
}
