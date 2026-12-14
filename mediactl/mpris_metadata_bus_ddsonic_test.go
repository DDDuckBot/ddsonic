//go:build linux

package mediactl

// #107: MPRIS Metadata and the Properties interface through a real, private
// D-Bus session bus (privateBus). Selective port of the behavior of cliamp
// 47355beb (Duc Nguyen Tien) and c88f6c2b (Bjarne Oeverli), MIT; see
// SOURCE-PROVENANCE.md. Synthetic track metadata only.

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/playback"
)

const playerIfaceName = "org.mpris.MediaPlayer2.Player"

// The tags of a synthetic track that the next, plainer track does not have.
var tagsOfFirst = []string{"xesam:artist", "xesam:album", "xesam:genre", "xesam:trackNumber", "xesam:url", "mpris:artUrl", "mpris:length"}

var (
	taggedTrack = playback.Track{Title: "Synthetic Tagged", Artist: "Synthetic Artist", Album: "Synthetic Album", Genre: "Synthetic Genre",
		TrackNumber: 3, URL: "file:///synthetic/tagged.flac", ArtURL: "file:///synthetic/tagged.jpg", Duration: 3 * time.Minute}
	plainTrack = playback.Track{Title: "Synthetic Plain"}
)

func asMetadata(t *testing.T, where string, v any) map[string]dbus.Variant {
	t.Helper()
	m, ok := v.(map[string]dbus.Variant)
	if !ok {
		t.Fatalf("%s Metadata is %T, want a{sv}", where, v)
	}
	return m
}

// checkPlain fails when m is not the plain track's own metadata.
func checkPlain(t *testing.T, where string, m map[string]dbus.Variant) {
	t.Helper()
	if got := m["xesam:title"].Value(); got != plainTrack.Title {
		t.Errorf("%s xesam:title = %v, want %q", where, got, plainTrack.Title)
	}
	for _, key := range tagsOfFirst {
		if v, ok := m[key]; ok {
			t.Errorf("%s Metadata keeps %s = %v of the track before", where, key, v.Value())
		}
	}
}

// After an ordinary change to a track with fewer tags, Get, GetAll and the
// PropertiesChanged signal carry only the new track's metadata.
func TestMPRISMetadataDropsTheTagsOfTheTrackBefore(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPlaying, Track: taggedTrack})

	watch, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { watch.Close() })
	if err := watch.AddMatchSignal(dbus.WithMatchObjectPath(mprisPath),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged")); err != nil {
		t.Fatal(err)
	}
	signals := make(chan *dbus.Signal, 16)
	watch.Signal(signals)

	r.svc.Update(playback.State{Status: playback.StatusPlaying, Track: plainTrack})

	v, err := r.client.GetProperty(playerIfaceName + ".Metadata")
	if err != nil {
		t.Fatalf("Get Metadata: %v", err)
	}
	checkPlain(t, "Get", asMetadata(t, "Get", v.Value()))

	var all map[string]dbus.Variant
	if err := r.client.Call("org.freedesktop.DBus.Properties.GetAll", 0, playerIfaceName).Store(&all); err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	checkPlain(t, "GetAll", asMetadata(t, "GetAll", all["Metadata"].Value()))
	if all["PlaybackStatus"].Value() != "Playing" {
		t.Errorf("GetAll PlaybackStatus = %v, want Playing", all["PlaybackStatus"].Value())
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case sig := <-signals:
			if len(sig.Body) < 2 || sig.Body[0] != playerIfaceName {
				continue
			}
			changed, _ := sig.Body[1].(map[string]dbus.Variant)
			md, ok := changed["Metadata"]
			if !ok {
				continue
			}
			checkPlain(t, "PropertiesChanged", asMetadata(t, "PropertiesChanged", md.Value()))
			return
		case <-deadline:
			t.Fatal("no PropertiesChanged with the new Metadata")
		}
	}
}

// wholeTrack reports whether m is wholly one of the two tracks' metadata.
func wholeTrack(m map[string]dbus.Variant) bool {
	want := map[any]int{taggedTrack.Title: len(tagsOfFirst), plainTrack.Title: 0}
	n, ok := want[m["xesam:title"].Value()]
	if !ok {
		return false
	}
	have := 0
	for _, key := range tagsOfFirst {
		if _, ok := m[key]; ok {
			have++
		}
	}
	return have == n
}

// checkOneTrack fails when m is not wholly one of the two tracks' metadata.
func checkOneTrack(t *testing.T, where string, m map[string]dbus.Variant) {
	t.Helper()
	switch m["xesam:title"].Value() {
	case taggedTrack.Title:
		for _, key := range tagsOfFirst {
			if _, ok := m[key]; !ok {
				t.Errorf("%s: tagged track's Metadata lacks %s", where, key)
			}
		}
	case plainTrack.Title:
		checkPlain(t, where, m)
	default:
		t.Errorf("%s: xesam:title = %v, want one of the two tracks", where, m["xesam:title"].Value())
	}
}

// Two ordinary clients read Metadata over the bus, one with Get and one
// with GetAll, while the player changes tracks and position as it plays.
// Each reply is wholly one track's metadata. Run with -race: a reply that
// godbus encodes while Update writes the map is a data race.
func TestMPRISMetadataReadsDuringTrackChanges(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPlaying, Track: taggedTrack})

	type reader struct {
		name string
		read func(dbus.BusObject) (map[string]dbus.Variant, error)
	}
	readers := []reader{
		{"Get", func(o dbus.BusObject) (map[string]dbus.Variant, error) {
			v, err := o.GetProperty(playerIfaceName + ".Metadata")
			if err != nil {
				return nil, err
			}
			m, _ := v.Value().(map[string]dbus.Variant)
			return m, nil
		}},
		{"GetAll", func(o dbus.BusObject) (map[string]dbus.Variant, error) {
			var all map[string]dbus.Variant
			if err := o.Call("org.freedesktop.DBus.Properties.GetAll", 0, playerIfaceName).Store(&all); err != nil {
				return nil, err
			}
			m, _ := all["Metadata"].Value().(map[string]dbus.Variant)
			return m, nil
		}},
	}

	stop := make(chan struct{})
	type result struct {
		name  string
		reads int
		err   error
		bad   []map[string]dbus.Variant
	}
	results := make(chan result, len(readers))
	for _, rd := range readers {
		conn, err := dbus.ConnectSessionBus()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		obj := conn.Object("org.mpris.MediaPlayer2."+appmeta.ClientName(), mprisPath)
		go func() {
			res := result{name: rd.name}
			defer func() { results <- res }()
			for {
				select {
				case <-stop:
					return
				default:
				}
				m, err := rd.read(obj)
				if err != nil {
					res.err = err
					return
				}
				res.reads++
				if !wholeTrack(m) && len(res.bad) < 3 {
					res.bad = append(res.bad, m)
				}
			}
		}()
	}

	tracks := []playback.Track{plainTrack, taggedTrack}
	for i := range 200 {
		r.svc.Update(playback.State{Status: playback.StatusPlaying, Track: tracks[i%2], Position: time.Duration(i) * time.Millisecond})
		time.Sleep(time.Millisecond)
	}
	close(stop)
	for range readers {
		res := <-results
		if res.err != nil {
			t.Errorf("%s reader: %v", res.name, res.err)
		}
		if res.reads == 0 {
			t.Errorf("%s reader made no read during the track changes", res.name)
		}
		for _, m := range res.bad {
			checkOneTrack(t, res.name+" reader", m)
		}
	}
}

// ddsonic implements neither TrackList nor Playlists. A Properties call on
// either fails with the standard UnknownInterface error and a message body,
// not godbus's body-less InterfaceNotFound. (Upstream 47355beb.)
func TestMPRISUnknownInterfaceErrorHasAMessage(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPaused})
	const wantName = "org.freedesktop.DBus.Error.UnknownInterface"
	for _, iface := range []string{"org.mpris.MediaPlayer2.TrackList", "org.mpris.MediaPlayer2.Playlists"} {
		for _, c := range []struct {
			member string
			args   []any
		}{
			{"Get", []any{iface, "Tracks"}},
			{"GetAll", []any{iface}},
			{"Set", []any{iface, "Tracks", dbus.MakeVariant([]dbus.ObjectPath{})}},
		} {
			err := r.client.Call("org.freedesktop.DBus.Properties."+c.member, 0, c.args...).Err
			var derr dbus.Error
			switch e := err.(type) {
			case dbus.Error:
				derr = e
			case *dbus.Error:
				derr = *e
			default:
				t.Errorf("%s(%s) error = %v (%T), want a D-Bus error", c.member, iface, err, err)
				continue
			}
			if derr.Name != wantName {
				t.Errorf("%s(%s) error name = %q, want %q", c.member, iface, derr.Name, wantName)
			}
			if len(derr.Body) != 1 || derr.Body[0] != "no such interface: "+iface {
				t.Errorf("%s(%s) error body = %#v, want the no-such-interface message", c.member, iface, derr.Body)
			}
		}
	}
}

// Preserved through the Properties wrapper: Metadata stays read-only, a
// Volume write still reaches the player, and the implemented interfaces
// still answer GetAll.
func TestMPRISPropertiesWrapperKeepsTheRest(t *testing.T) {
	r := newBusRig(t, playback.State{Status: playback.StatusPlaying, VolumeDB: -12, Track: plainTrack})

	err := r.client.Call("org.freedesktop.DBus.Properties.Set", 0, playerIfaceName, "Metadata",
		dbus.MakeVariant(map[string]dbus.Variant{"xesam:title": dbus.MakeVariant("Synthetic Write")})).Err
	if derr, ok := err.(dbus.Error); !ok || derr.Name != "org.freedesktop.DBus.Properties.Error.ReadOnly" {
		t.Errorf("Set Metadata error = %v, want ReadOnly", err)
	}
	r.noCommand()
	v, err := r.client.GetProperty(playerIfaceName + ".Metadata")
	if err != nil {
		t.Fatal(err)
	}
	checkPlain(t, "after Set", asMetadata(t, "after Set", v.Value()))

	if err := r.write(dbToLinear(-6)); err != nil {
		t.Fatalf("Set Volume: %v", err)
	}
	if msg, ok := r.apply().(playback.SetVolumeMsg); !ok || !near(msg.VolumeDB, -6) {
		t.Errorf("Set Volume sent %#v, want SetVolumeMsg -6 dB", msg)
	}

	for _, iface := range []string{"org.mpris.MediaPlayer2", playerIfaceName} {
		var all map[string]dbus.Variant
		if err := r.client.Call("org.freedesktop.DBus.Properties.GetAll", 0, iface).Store(&all); err != nil {
			t.Errorf("GetAll(%s): %v", iface, err)
		}
	}
}
