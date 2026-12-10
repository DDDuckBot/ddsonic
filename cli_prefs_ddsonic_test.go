package main

// ddsonic (#274, Omakase III): preference commands. A bare command reads the
// running player's state and changes nothing; an explicit value sets it, and
// "list" names the choices, without a running player where that is
// meaningful. Values the player would refuse, or that the command does not
// take, fail before anything is sent.

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/player"
)

// prefPlayer is a running player's socket whose runtime answers state.get
// with snapshot and succeeds every operation with results[operation] (or
// {"ok":true}). It records each request as "state.get" or
// "OPERATION PARAMS".
type prefPlayer struct {
	mu       sync.Mutex
	got      []string
	snapshot ipc.RuntimeSnapshot
	results  map[string]string
}

func startPrefPlayer(t *testing.T, snapshot ipc.RuntimeSnapshot, results map[string]string) *prefPlayer {
	t.Helper()
	soundsConfigDir(t)
	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	p := &prefPlayer{snapshot: snapshot, results: results}
	jobs := srv.JobStore()
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(ctx context.Context, req ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if req.Method == "state.get" {
			p.got = append(p.got, "state.get")
			snap := p.snapshot
			return ipc.V2Result{Snapshot: &snap}, nil
		}
		p.got = append(p.got, req.Operation+" "+string(req.Params))
		result := `{"ok":true}`
		if r, ok := p.results[req.Operation]; ok {
			result = r
		}
		job, err := jobs.CreateWithContext(ctx, req.Operation)
		if err != nil {
			return ipc.V2Result{}, &ipc.V2Error{Code: ipc.V2ErrorCodeInternal, Message: ipc.V2MessageInternal}
		}
		if _, err := jobs.Start(job.ID); err == nil {
			_ = jobs.Succeed(job.ID, json.RawMessage(result))
		}
		return ipc.V2Result{Job: &job}, nil
	}))
	srv.SetOperationRegistry(ddsonicOperations())
	return p
}

func (p *prefPlayer) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

func (p *prefPlayer) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = nil
}

func boolPtr(b bool) *bool { return &b }

// A bare preference command prints the player's state from state.get and
// sends no operation, however often it is asked.
func TestBarePreferenceCommandsQueryWithoutChanging(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{
		Shuffle: boolPtr(true), Repeat: "all", Volume: -4.5, Speed: 1.25,
		EQPreset: "Rock", Visualizer: "Bars", Theme: &ipc.ThemeInfo{Name: "nord"},
		Device: "alsa_output.test",
		Track:  &ipc.TrackInfo{Path: "ddsonic-noise:pink", Title: "Pink noise"},
	}, nil)
	for _, tc := range []struct {
		cmd, want string
	}{
		{"shuffle", "Shuffle: on\n"},
		{"repeat", "Repeat: all\n"},
		{"volume", "Volume: -4.5 dB\n"},
		{"speed", "Speed: 1.25x\n"},
		{"eq", "EQ: Rock\n"},
		{"vis", "Visualizer: Bars\n"},
		{"theme", "Theme: nord\n"},
		{"device", "Audio device: alsa_output.test\n"},
		{"sound", "Sound: pink (Pink noise)\n"},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			for range 3 {
				p.reset()
				out, err := runSoundsCLI(t, tc.cmd)
				if err != nil {
					t.Fatalf("%s: %v", tc.cmd, err)
				}
				if out != tc.want {
					t.Errorf("%s printed %q, want %q", tc.cmd, out, tc.want)
				}
				if got := p.requests(); !slices.Equal(got, []string{"state.get"}) {
					t.Errorf("%s sent %q, want only state.get", tc.cmd, got)
				}
			}
		})
	}
}

// What a bare query prints when the player has nothing set.
func TestBarePreferenceQueriesOfDefaults(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{
		Shuffle: boolPtr(false), Repeat: "off",
		Track: &ipc.TrackInfo{Path: "/music/song.mp3", Title: "Song"},
	}, nil)
	for _, tc := range []struct {
		cmd, want string
	}{
		{"shuffle", "Shuffle: off\n"},
		{"repeat", "Repeat: off\n"},
		{"device", "Audio device: system default\n"},
		{"sound", "Sound: none\n"},
	} {
		out, err := runSoundsCLI(t, tc.cmd)
		if err != nil || out != tc.want {
			t.Errorf("%s = %q, %v; want %q", tc.cmd, out, err, tc.want)
		}
	}
	for _, got := range p.requests() {
		if got != "state.get" {
			t.Errorf("sent %q", got)
		}
	}
}

// An explicit value sets the preference, in any case, and the command
// prints what the player then reports.
func TestExplicitModeValuesSet(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, map[string]string{
		"shuffle": `{"ok":true,"shuffle":true}`,
		"repeat":  `{"ok":true,"repeat":"one"}`,
	})
	for _, tc := range []struct {
		args       []string
		sent, want string
	}{
		{[]string{"shuffle", "on"}, `shuffle {"name":"on"}`, "Shuffle: on\n"},
		{[]string{"shuffle", "OFF"}, `shuffle {"name":"off"}`, "Shuffle: on\n"},
		{[]string{"shuffle", "Toggle"}, `shuffle {"name":"toggle"}`, "Shuffle: on\n"},
		{[]string{"repeat", "one"}, `repeat {"name":"one"}`, "Repeat: one\n"},
		{[]string{"repeat", "ALL"}, `repeat {"name":"all"}`, "Repeat: one\n"},
		{[]string{"repeat", "off"}, `repeat {"name":"off"}`, "Repeat: one\n"},
		{[]string{"repeat", "cycle"}, `repeat {"name":"cycle"}`, "Repeat: one\n"},
	} {
		p.reset()
		out, err := runSoundsCLI(t, tc.args...)
		if err != nil {
			t.Fatalf("%q: %v", tc.args, err)
		}
		if got := p.requests(); !slices.Equal(got, []string{tc.sent}) {
			t.Errorf("%q sent %q, want %s", tc.args, got, tc.sent)
		}
		if out != tc.want {
			t.Errorf("%q printed %q, want %q", tc.args, out, tc.want)
		}
	}
}

// A value a preference command does not take fails, naming the ones it
// does, and nothing is sent: not a blank, a typo, a number, or a second
// value.
func TestPreferenceCommandsRejectBadValues(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"shuffle", ""}, "on, off, toggle"},
		{[]string{"shuffle", "yes"}, "on, off, toggle"},
		{[]string{"shuffle", "-1"}, "on, off, toggle"},
		{[]string{"shuffle", "on", "off"}, "usage"},
		{[]string{"repeat", ""}, "off, all, one, cycle"},
		{[]string{"repeat", "two"}, "off, all, one, cycle"},
		{[]string{"repeat", "all", "one"}, "usage"},
		{[]string{"volume", "loud"}, "dB"},
		{[]string{"volume", "NaN"}, "dB"},
		{[]string{"volume", "+Inf"}, "dB"},
		{[]string{"volume", "-3", "-4"}, "usage"},
		{[]string{"speed", "fast"}, "0.25"},
		{[]string{"speed", "0"}, "0.25"},
		{[]string{"speed", "-1"}, "0.25"},
		{[]string{"speed", "2.5"}, "0.25"},
		{[]string{"speed", "Inf"}, "0.25"},
		{[]string{"seek", "NaN"}, "seconds"},
		{[]string{"seek", "soon"}, "seconds"},
		{[]string{"eq", "Bogus"}, "eq list"},
		{[]string{"eq", " "}, "eq list"},
		{[]string{"vis", ""}, "vis list"},
		{[]string{"theme", ""}, "theme list"},
		{[]string{"device", ""}, "device list"},
		{[]string{"sound", ""}, "sound list"},
		{[]string{"sound", "purple"}, "sound list"},
		{[]string{"sound", "pink", "rain"}, "usage"},
	} {
		_, err := runSoundsCLI(t, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q = %v, want an error naming %q", tc.args, err, tc.want)
		}
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// Negative numbers are values, not options: a relative seek back and a
// volume cut reach the player as given.
func TestNegativeNumbersAreValues(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, map[string]string{
		"volume": `{"ok":true,"volume":-6}`,
	})
	for _, tc := range []struct {
		args []string
		sent string
	}{
		{[]string{"volume", "-6"}, `volume {"value":-6}`},
		{[]string{"seek", "-10"}, `seek {"value":-10}`},
		{[]string{"seek", "-2.5"}, `seek {"value":-2.5}`},
	} {
		p.reset()
		if _, err := runSoundsCLI(t, tc.args...); err != nil {
			t.Fatalf("%q: %v", tc.args, err)
		}
		if got := p.requests(); !slices.Equal(got, []string{tc.sent}) {
			t.Errorf("%q sent %q, want %s", tc.args, got, tc.sent)
		}
	}
}

// volume and speed print the value the player reports after the change.
func TestVolumeAndSpeedReportTheResult(t *testing.T) {
	startPrefPlayer(t, ipc.RuntimeSnapshot{}, map[string]string{
		"volume": `{"ok":true,"volume":-30}`,
		"speed":  `{"ok":true,"speed":0.75}`,
	})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"volume", "-40"}, "Volume: -30 dB\n"},
		{[]string{"speed", "0.75"}, "Speed: 0.75x\n"},
	} {
		out, err := runSoundsCLI(t, tc.args...)
		if err != nil || out != tc.want {
			t.Errorf("%q = %q, %v; want %q", tc.args, out, err, tc.want)
		}
	}
}

// "eq NAME" takes a built-in preset or Custom, in any case.
func TestEQTakesKnownPresets(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, map[string]string{"eq": `{"ok":true,"eq_preset":"Bass Boost"}`})
	for _, name := range []string{"bass boost", "Custom", "FLAT"} {
		p.reset()
		if _, err := runSoundsCLI(t, "eq", name); err != nil {
			t.Fatalf("eq %q: %v", name, err)
		}
		if got := p.requests(); len(got) != 1 || !strings.HasPrefix(got[0], "eq ") {
			t.Errorf("eq %q sent %q", name, got)
		}
	}
}

// listen is a socket that records connections and answers none: a command
// that must not dial the player fails the test if it does.
func listen(t *testing.T) *atomic.Int32 {
	t.Helper()
	ln, err := net.Listen("unix", ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
	return &accepted
}

// "list" names the choices without a player: no connection is made.
func TestListsNeedNoPlayer(t *testing.T) {
	soundsConfigDir(t)
	accepted := listen(t)
	t.Setenv("PATH", t.TempDir()) // no pactl (Linux): the device listing fails, offline
	for _, tc := range []struct {
		args []string
		want string // a line the listing has
	}{
		{[]string{"sound", "list"}, `(?m)^  pink +Pink noise$`},
		{[]string{"sound", "LIST"}, `(?m)^Generated Noise$`},
		{[]string{"eq", "list"}, `(?m)^  Bass Boost$`},
		{[]string{"eq", "list"}, `(?m)^  Custom$`},
	} {
		out, err := runSoundsCLI(t, tc.args...)
		if err != nil {
			t.Fatalf("%q: %v", tc.args, err)
		}
		if !regexp.MustCompile(tc.want).MatchString(out) {
			t.Errorf("%q lacks %s:\n%s", tc.args, tc.want, out)
		}
	}
	out, err := runSoundsCLI(t, "device", "list")
	switch runtime.GOOS {
	case "linux", "android":
		if err == nil || !strings.Contains(err.Error(), "pactl") {
			t.Errorf("device list without pactl = %v, want the listing's own error", err)
		}
	default:
		// Core Audio on macOS lists the machine's devices without pactl, and
		// other platforms have their own listing or none: "device list"
		// reports the system's own listing, whatever devices it has.
		devices, want := player.ListAudioDevices()
		switch {
		case want != nil:
			if err == nil || err.Error() != want.Error() {
				t.Errorf("device list = %v, want the listing's own error %q", err, want)
			}
		case err != nil:
			t.Errorf("device list = %v, want the system's %d devices", err, len(devices))
		case len(devices) == 0:
			if out != "No audio output devices found.\n" {
				t.Errorf("device list printed %q, want no devices found", out)
			}
		default:
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if len(lines) != len(devices) {
				t.Errorf("device list printed %d lines for %d devices:\n%s", len(lines), len(devices), out)
				break
			}
			for i, d := range devices {
				marker := "  "
				if d.Active {
					marker = "* "
				}
				if !strings.HasPrefix(lines[i], marker) || !strings.Contains(lines[i], d.Description) || !strings.HasSuffix(lines[i], " "+d.Name) {
					t.Errorf("device list line %q, want %q%s ... %s", lines[i], marker, d.Description, d.Name)
				}
			}
		}
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("connected %d times, want none", n)
	}
}

// "sound NAME" plays the sound in the running player through v2
// track.play, as Enter on it in Sounds would, and says what it played.
func TestSoundPlaysThroughTrackPlay(t *testing.T) {
	p := startPrefPlayer(t, ipc.RuntimeSnapshot{}, nil)
	out, err := runSoundsCLI(t, "sound", "Pink Noise")
	if err != nil {
		t.Fatal(err)
	}
	want := `track.play {"track":{"title":"Pink noise","album":"Generated Noise","path":"ddsonic-noise:pink","realtime":true}}`
	if got := p.requests(); !slices.Equal(got, []string{want}) {
		t.Errorf("sent %q, want %s", got, want)
	}
	if out != "Playing sound: pink (Pink noise)\n" {
		t.Errorf("printed %q", out)
	}
}

// The startup "list" values are gone: "sound list" and "device list" list.
// "--sound list" is a name no sound has, and "--device list" is refused;
// neither starts the player.
func TestStartupListValuesAreRetired(t *testing.T) {
	soundsConfigDir(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--sound", "list"}, "sound list"},
		{[]string{"--device", "list"}, "device list"},
		{[]string{"--device=LIST"}, "device list"},
	} {
		out, err := runSoundsCLI(t, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) || reachedPlayer(err) {
			t.Errorf("%q = %v, want a refusal naming %q", tc.args, err, tc.want)
		}
		if out != "" {
			t.Errorf("%q listed:\n%s", tc.args, out)
		}
	}
}

// "remote sound" was the first slice's runtime sound; "sound" replaces it,
// with no alias.
func TestRemoteSoundIsReplacedBySound(t *testing.T) {
	app := ddsonicApp()
	if app.Command("remote").Command("sound") != nil {
		t.Error("remote sound is still a command")
	}
	if app.Command("sound") == nil {
		t.Error("sound is not a command")
	}
}

// Without a player, a bare query or a change says the player is not
// running; nothing is started.
func TestPreferenceCommandsWithoutAPlayer(t *testing.T) {
	soundsConfigDir(t)
	for _, args := range [][]string{{"shuffle"}, {"repeat"}, {"device"}, {"sound"}, {"volume"}, {"shuffle", "on"}, {"sound", "pink"}} {
		_, err := runSoundsCLI(t, args...)
		if err == nil || !strings.Contains(err.Error(), "is not running") {
			t.Errorf("%q = %v, want not running", args, err)
		}
		if reachedPlayer(err) {
			t.Errorf("%q started the player", args)
		}
	}
}
