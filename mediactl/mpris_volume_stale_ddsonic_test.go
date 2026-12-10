//go:build linux

package mediactl

// Homeward §8, review R1: a client's Volume write is published back as the
// level it sets only once the model has applied it. An Update with the
// state from before the write (a position tick) must not flick the
// property, or its PropertiesChanged signals, back to the old level; a real
// change of the level from elsewhere is still published at once.

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bjarneo/cliamp/internal/playback"
)

// volumeWatch is a second client on the private bus that records every
// Volume the service signals, as a desktop's volume indicator would.
type volumeWatch struct {
	t    *testing.T
	obj  dbus.BusObject
	sigs chan *dbus.Signal
}

func watchVolume(t *testing.T, r *busRig) *volumeWatch {
	t.Helper()
	conn, err := dbus.ConnectSessionBus(dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(mprisPath),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"),
	); err != nil {
		t.Fatal(err)
	}
	w := &volumeWatch{t: t, obj: conn.Object(r.client.Destination(), mprisPath), sigs: make(chan *dbus.Signal, 64)}
	conn.Signal(w.sigs)
	return w
}

// seen returns the Volumes signalled so far. A Get on the watcher's own
// connection first: the bus delivers the signals sent before its reply
// ahead of it.
func (w *volumeWatch) seen() []float64 {
	w.t.Helper()
	if _, err := w.obj.GetProperty("org.mpris.MediaPlayer2.Player.Volume"); err != nil {
		w.t.Fatal(err)
	}
	var vols []float64
	deadline := time.After(100 * time.Millisecond)
	for {
		select {
		case s := <-w.sigs:
			if len(s.Body) < 2 {
				continue
			}
			changed, _ := s.Body[1].(map[string]dbus.Variant)
			if v, ok := changed["Volume"]; ok {
				vols = append(vols, v.Value().(float64))
			}
		case <-deadline:
			return vols
		}
	}
}

// R1's case: at 0 dB a client writes 0 (mute); a tick with the old state
// runs before the mute is applied. Neither the property nor its signals
// go back to the 0 dB Volume; once applied it reads 0.
func TestStaleUpdateDoesNotRepublishTheOldVolume(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write float64
		want  float64 // the Volume once applied
	}{
		{"mute", 0, 0},
		{"a level", dbToLinear(-20), dbToLinear(-20)},
		{"below the floor", 1e-9, dbToLinear(-50)},
		{"above 1 from 0 dB", 1.5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newBusRig(t, playback.State{Status: playback.StatusPlaying, VolumeDB: 0})
			w := watchVolume(t, r)
			old := dbToLinear(0)
			if err := r.write(tc.write); err != nil {
				t.Fatal(err)
			}
			stale := r.state
			stale.Position = time.Second
			r.svc.Update(stale) // the tick, before the event loop applies the write
			r.svc.Update(stale)
			if got := r.read(); got == old {
				t.Errorf("after a stale tick: Volume reads the old %v", got)
			}
			r.apply()
			if got := r.read(); !near(got, tc.want) {
				t.Errorf("applied: Volume reads %v, want %v", got, tc.want)
			}
			for i, v := range w.seen() {
				if v == old {
					t.Errorf("signal %d flicked back to the old Volume %v", i, v)
				}
			}
		})
	}
}

// Rapid writes, each queued before the model gets to them, with stale
// ticks in between: no signal ever returns to the level from before the
// first write, and the property settles on the last write's level.
func TestRapidWritesSettleOnTheLast(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPlaying, VolumeDB: -6})
	w := watchVolume(t, r)
	old := dbToLinear(-6)
	writes := []float64{0.2, 0, 0.9, 1e-9, 0.5}
	stale := r.state
	for i, v := range writes {
		if err := r.write(v); err != nil {
			t.Fatal(err)
		}
		stale.Position = time.Duration(i+1) * time.Second
		r.svc.Update(stale)
	}
	for range writes {
		r.apply()
	}
	if got, want := r.read(), dbToLinear(linearToDb(0.5)); !near(got, want) {
		t.Errorf("settled at %v, want %v", got, want)
	}
	seen := w.seen()
	for i, v := range seen {
		if v == old {
			t.Errorf("signal %d (%v) returned to the level before the writes", i, seen)
		}
	}
	if len(seen) == 0 || !near(seen[len(seen)-1], dbToLinear(linearToDb(0.5))) {
		t.Errorf("last signal of %v, want the last write's level", seen)
	}
}

// A real change of the level from elsewhere (a key, the CLI) while a
// write waits is published at once, and the write, applied later, is
// published in its turn.
func TestExternalChangeIsPublishedWhileAWriteWaits(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPlaying, VolumeDB: -6})
	w := watchVolume(t, r)
	if err := r.write(dbToLinear(-30)); err != nil {
		t.Fatal(err)
	}
	r.state.VolumeDB = -12 // + or - or ddsonic volume, applied first
	r.svc.Update(r.state)
	if got, want := r.read(), dbToLinear(-12); !near(got, want) {
		t.Fatalf("external change: Volume reads %v, want %v", got, want)
	}
	r.apply()
	if got, want := r.read(), dbToLinear(-30); !near(got, want) {
		t.Fatalf("write applied: Volume reads %v, want %v", got, want)
	}
	r.state.Muted = true // M
	r.svc.Update(r.state)
	if got := r.read(); got != 0 {
		t.Fatalf("M: Volume reads %v, want 0", got)
	}
	seen := w.seen()
	// The first is godbus signalling the client's own write as it stores it.
	want := []float64{dbToLinear(-30), dbToLinear(-12), dbToLinear(-30), 0}
	if len(seen) != len(want) {
		t.Fatalf("signals %v, want %v", seen, want)
	}
	for i := range want {
		if !near(seen[i], want[i]) {
			t.Fatalf("signals %v, want %v", seen, want)
		}
	}
}
