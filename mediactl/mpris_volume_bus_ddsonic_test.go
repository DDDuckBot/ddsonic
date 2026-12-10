//go:build linux

package mediactl

// Homeward §8: MPRIS Volume through a real, private D-Bus session bus. A
// dbus-daemon of the test's own on a socket in a temporary directory; never
// the desktop's bus, its mixer, or a live service.

import (
	"bufio"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/godbus/dbus/v5"

	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/playback"
)

const mprisPath = dbus.ObjectPath("/org/mpris/MediaPlayer2")

// privateBus starts a session dbus-daemon for the test and points
// DBUS_SESSION_BUS_ADDRESS at it.
func privateBus(t *testing.T) {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "bus.conf")
	if err := os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=`+filepath.Join(dir, "bus")+`</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--config-file="+conf, "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon address: %v", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))
}

// busRig is ddsonic's MPRIS service on the private bus, a model that
// applies its commands as the event loop does, and a desktop client.
type busRig struct {
	t      *testing.T
	svc    *Service
	client dbus.BusObject

	state playback.State
	got   chan tea.Msg
}

func newBusRig(t *testing.T, start playback.State) *busRig {
	t.Helper()
	privateBus(t)
	r := &busRig{t: t, state: start, got: make(chan tea.Msg, 16)}
	svc, err := New(func(msg tea.Msg) { r.got <- msg })
	if err != nil {
		t.Fatalf("New() on the private bus: %v", err)
	}
	t.Cleanup(svc.Close)
	r.svc = svc
	conn, err := dbus.ConnectSessionBus(dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	r.client = conn.Object("org.mpris.MediaPlayer2."+appmeta.ClientName(), mprisPath)
	svc.Update(start)
	return r
}

// apply is the model's side, as ui/model and the daemon handle the two
// commands: a level stores and unmutes, mute keeps the level.
func (r *busRig) apply() tea.Msg {
	r.t.Helper()
	select {
	case msg := <-r.got:
		switch msg := msg.(type) {
		case playback.SetVolumeMsg:
			r.state.VolumeDB, r.state.Muted = msg.VolumeDB, false
		case playback.MuteMsg:
			r.state.Muted = true
		}
		r.svc.Update(r.state)
		return msg
	case <-time.After(2 * time.Second):
		r.t.Fatal("no command from the Volume write")
		return nil
	}
}

func (r *busRig) noCommand() {
	r.t.Helper()
	select {
	case msg := <-r.got:
		r.t.Fatalf("unexpected command %#v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func (r *busRig) read() float64 {
	r.t.Helper()
	v, err := r.client.GetProperty("org.mpris.MediaPlayer2.Player.Volume")
	if err != nil {
		r.t.Fatalf("Get Volume: %v", err)
	}
	f, ok := v.Value().(float64)
	if !ok {
		r.t.Fatalf("Volume is %T, want a double", v.Value())
	}
	return f
}

func (r *busRig) write(v float64) error {
	return r.client.SetProperty("org.mpris.MediaPlayer2.Player.Volume", dbus.MakeVariant(v))
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

// Reading and changing the level and mute over the bus: 0 mutes and reads
// 0 with the level kept, a positive Volume unmutes at its level, values out
// of range read back as the level they set, and NaN is refused.
func TestMPRISVolumeOverTheBus(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPlaying, VolumeDB: -12})
	if got, want := r.read(), dbToLinear(-12); !near(got, want) {
		t.Fatalf("start at -12 dB: Volume = %v, want %v", got, want)
	}

	steps := []struct {
		name      string
		write     float64
		want      tea.Msg
		read      float64
		wantDB    float64
		wantMuted bool
	}{
		{"mute", 0, playback.MuteMsg{}, 0, -12, true},
		{"floor unmutes", 1e-9, playback.SetVolumeMsg{VolumeDB: -50}, dbToLinear(-50), -50, false},
		{"below the floor at the floor", 1e-6, playback.SetVolumeMsg{VolumeDB: -50}, dbToLinear(-50), -50, false},
		{"mute at the floor", 0, playback.MuteMsg{}, 0, -50, true},
		{"0 dB", dbToLinear(0), playback.SetVolumeMsg{VolumeDB: 0}, dbToLinear(0), 0, false},
		{"above 1", 1.5, playback.SetVolumeMsg{VolumeDB: 6}, 1, 6, false},
		{"above 1 at the ceiling", 3, playback.SetVolumeMsg{VolumeDB: 6}, 1, 6, false},
		{"below 0", -0.25, playback.MuteMsg{}, 0, 6, true},
		{"positive again", dbToLinear(-40), playback.SetVolumeMsg{VolumeDB: -40}, dbToLinear(-40), -40, false},
	}
	for _, s := range steps {
		if err := r.write(s.write); err != nil {
			t.Fatalf("%s: Set Volume %v: %v", s.name, s.write, err)
		}
		msg := r.apply()
		if sv, ok := msg.(playback.SetVolumeMsg); ok {
			want := s.want.(playback.SetVolumeMsg)
			if math.Abs(sv.VolumeDB-want.VolumeDB) > 1e-9 {
				t.Fatalf("%s: command %#v, want %#v", s.name, msg, s.want)
			}
		} else if msg != s.want {
			t.Fatalf("%s: command %#v, want %#v", s.name, msg, s.want)
		}
		if got := r.read(); !near(got, s.read) {
			t.Fatalf("%s: Volume reads %v, want %v", s.name, got, s.read)
		}
		if math.Abs(r.state.VolumeDB-s.wantDB) > 1e-9 || r.state.Muted != s.wantMuted {
			t.Fatalf("%s: level %v muted %v, want %v muted %v", s.name, r.state.VolumeDB, r.state.Muted, s.wantDB, s.wantMuted)
		}
	}

	before := r.read()
	if err := r.write(math.NaN()); err == nil {
		t.Error("Set Volume NaN succeeded, want refused")
	}
	r.noCommand()
	if got := r.read(); got != before {
		t.Errorf("after NaN: Volume reads %v, want %v", got, before)
	}
}

// A player that starts muted, or at the floor, reads so from the start,
// never the property's initial 1.0.
func TestMPRISVolumeReadsTheStartingState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state playback.State
		want  float64
	}{
		{"muted", playback.State{VolumeDB: -6, Muted: true}, 0},
		{"floor", playback.State{VolumeDB: -50}, dbToLinear(-50)},
		{"ceiling", playback.State{VolumeDB: 6}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newBusRig(t, tc.state)
			if got := r.read(); !near(got, tc.want) {
				t.Errorf("Volume = %v, want %v", got, tc.want)
			}
		})
	}
}

// The rest of the player interface is as it was: the volume is writable,
// the transport and the metadata still answer.
func TestMPRISInterfaceIsPreserved(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPaused, VolumeDB: -6, Track: playback.Track{Title: "Synthetic Tone"}})
	var xml string
	if err := r.client.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&xml); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xml, `<property name="Volume" type="d" access="readwrite"/>`) {
		t.Error("Volume is no longer a readwrite double")
	}
	for prop, want := range map[string]any{
		"PlaybackStatus": "Paused",
		"CanControl":     true,
		"CanPlay":        true,
		"CanGoNext":      true,
	} {
		v, err := r.client.GetProperty("org.mpris.MediaPlayer2.Player." + prop)
		if err != nil || v.Value() != want {
			t.Errorf("%s = %v (%v), want %v", prop, v.Value(), err, want)
		}
	}
	v, err := r.client.GetProperty("org.mpris.MediaPlayer2.Player.Metadata")
	if err != nil {
		t.Fatal(err)
	}
	if md, _ := v.Value().(map[string]dbus.Variant); md["xesam:title"].Value() != "Synthetic Tone" {
		t.Errorf("Metadata title = %v, want Synthetic Tone", md["xesam:title"])
	}
	if err := r.client.Call("org.mpris.MediaPlayer2.Player.PlayPause", 0).Err; err != nil {
		t.Fatal(err)
	}
	if msg := r.apply(); msg != (playback.PlayPauseMsg{}) {
		t.Errorf("PlayPause sent %#v", msg)
	}
}
