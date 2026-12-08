package main

// ddsonic: Sounds on the command line (#274). "--sound NAME" starts with a
// sound from Sounds, "sound list" names them, and "sound NAME" plays one in
// the running player through the v2 track.play operation.

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ipc"
)

// soundsConfigDir is a config folder with a socket path short enough for
// any TMPDIR, holding a config.toml that does not parse: a command line
// that wrongly got as far as starting the player fails on it, loudly,
// instead of opening the TUI.
func soundsConfigDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "dd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	setConfigDirEnv(t, map[string]string{"DDSONIC_CONFIG_DIR": dir, "HOME": t.TempDir()})
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("not toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runSoundsCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	app := ddsonicApp()
	var out bytes.Buffer
	app.Writer = &out
	err := app.Run(context.Background(), append([]string{appdir.Name}, args...))
	return out.String(), err
}

// "sound list" names every sound by the ID --sound and sound take, under
// its list, and starts nothing.
func TestSoundListNamesTheSounds(t *testing.T) {
	soundsConfigDir(t)
	out, err := runSoundsCLI(t, "sound", "list")
	if err != nil {
		t.Fatalf("sound list: %v", err)
	}
	for _, want := range []string{
		`(?m)^Ambient Sounds$`,
		`(?m)^  rain +Rain$`,
		`(?m)^  spaceship-1 +Spaceship 1$`,
		`(?m)^Generated Noise$`,
		`(?m)^  pink +Pink noise$`,
	} {
		if !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("sound list lacks %s:\n%s", want, out)
		}
	}
	if strings.Index(out, "Ambient Sounds") > strings.Index(out, "Generated Noise") {
		t.Errorf("sound list is not in menu order:\n%s", out)
	}
}

// A --sound that cannot be told apart from the other ways of choosing what
// plays, or names no sound, is refused before the player starts. The old
// inputs alone still reach it (and fail here on the unparsable config).
func TestSoundRefusesAmbiguousStarts(t *testing.T) {
	soundsConfigDir(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--sound", "pink", "song.mp3"}, "--sound"},
		{[]string{"--sound", "pink", "--playlist", "Mix"}, "--playlist"},
		{[]string{"--sound", "purple"}, `"ddsonic sound list"`},
		{[]string{"--sound", "spaceship"}, `"ddsonic sound list"`},
		{[]string{"--sound", ""}, `"ddsonic sound list"`},
	} {
		_, err := runSoundsCLI(t, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) || reachedPlayer(err) {
			t.Errorf("%q = %v, want a refusal naming %s", tc.args, err, tc.want)
		}
	}
	for _, args := range [][]string{{"song.mp3"}, {"--playlist", "Mix"}, {"--sound", "pink"}} {
		if _, err := runSoundsCLI(t, args...); !reachedPlayer(err) {
			t.Errorf("%q = %v, want it to reach the player's config check", args, err)
		}
	}
}

// reachedPlayer reports whether err is the player's refusal of
// soundsConfigDir's config.toml: the command line was accepted.
func reachedPlayer(err error) bool {
	var syntax *config.SyntaxError
	return errors.As(err, &syntax)
}

// "sound NAME" plays the sound in the running player as v2 track.play
// plays any supplied track: added to the list and played now. The player
// here is the daemon's dispatcher, as the TUI's handles track.play alike.
func TestSoundPlaysInTheRunningPlayer(t *testing.T) {
	soundsConfigDir(t)
	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	d, engine := newDaemonV2TestDaemon()
	engine.playing = false
	d.control = make(chan any, 4)
	srv.SetV2Dispatcher(newDaemonV2Dispatcher(d, srv.JobStore()))
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case msg := <-d.control:
				d.handleMessage(msg)
			case <-stop:
				return
			}
		}
	}()

	out, err := runSoundsCLI(t, "sound", "Pink noise")
	if err != nil {
		t.Fatalf("sound: %v", err)
	}
	if out != "Playing sound: pink (Pink noise)\n" {
		t.Errorf("printed %q", out)
	}
	d.mu.Lock()
	track, _ := d.playlist.Current()
	d.mu.Unlock()
	if track.Path != "ddsonic-noise:pink" || track.Title != "Pink noise" || !track.Realtime {
		t.Errorf("playing %#v, want Pink noise", track)
	}
	if !engine.playing {
		t.Error("the player did not start")
	}
}

// A name that is no sound's is refused before anything is sent.
func TestSoundRefusesUnknownWithoutDialing(t *testing.T) {
	soundsConfigDir(t)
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
	for _, args := range [][]string{{"sound", "purple"}, {"sound", ""}, {"sound", "pink", "rain"}} {
		if _, err := runSoundsCLI(t, args...); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
	_ = ln.Close()
	<-done
	if n := accepted.Load(); n != 0 {
		t.Errorf("connected %d times, want none", n)
	}
}
