package main

// ddsonic (#274, Omakase III CLI): the start options --volume, --device and
// --eq in place of --vol, --audio-device and --eq-preset; "playlist play
// NAME" in place of "load"; a command word before a path of the same name,
// with "./NAME" and "--" for the path; and a start whose files, folders or
// playlists hold nothing to play says so.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/resolve"
)

// startOverrides runs the shipped command line with the start replaced by a
// recorder, so it shows what a start would be given.
func startOverrides(t *testing.T, args ...string) (config.Overrides, []string, error) {
	t.Helper()
	app := ddsonicApp()
	var ov config.Overrides
	var positional []string
	app.Action = func(_ context.Context, c *cli.Command) error {
		var err error
		ov, err = overridesFromFlags(c)
		positional = c.Args().Slice()
		return err
	}
	err := app.Run(context.Background(), append([]string{"ddsonic"}, args...))
	return ov, positional, err
}

func TestStartOptionsTakeTheirCanonicalNames(t *testing.T) {
	ov, args, err := startOverrides(t, "--volume", "-5", "--device", "USB DAC", "--eq", "Bass Boost", "a b.mp3", "-")
	if err != nil {
		t.Fatal(err)
	}
	if ov.Volume == nil || *ov.Volume != -5 {
		t.Errorf("--volume -5 gave %v", ov.Volume)
	}
	if ov.AudioDevice == nil || *ov.AudioDevice != "USB DAC" {
		t.Errorf("--device gave %v", ov.AudioDevice)
	}
	if ov.EQPreset == nil || *ov.EQPreset != "Bass Boost" {
		t.Errorf("--eq gave %v", ov.EQPreset)
	}
	if !slices.Equal(args, []string{"a b.mp3", "-"}) {
		t.Errorf("positional %q", args)
	}
	ov, _, err = startOverrides(t, "--volume=3", "--eq=Rock", "--device=hw:1")
	if err != nil || *ov.Volume != 3 || *ov.EQPreset != "Rock" || *ov.AudioDevice != "hw:1" {
		t.Errorf("--name=value forms: %v %+v", err, ov)
	}
	ov, _, err = startOverrides(t, "x.mp3")
	if err != nil || ov.Volume != nil || ov.AudioDevice != nil || ov.EQPreset != nil {
		t.Errorf("unset options set overrides: %v %+v", err, ov)
	}
}

// The old names are gone, with no alias: each is an unknown option and
// nothing starts.
func TestOldStartOptionNamesAreRefused(t *testing.T) {
	for _, args := range [][]string{
		{"--vol", "2"}, {"--vol=2"}, {"-vol", "2"},
		{"--audio-device", "list"}, {"--audio-device=hw:1"},
		{"--eq-preset", "Rock"}, {"--eq-preset=Rock", "a.mp3"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			started := false
			app := ddsonicApp()
			app.Action = func(context.Context, *cli.Command) error { started = true; return nil }
			err := app.Run(context.Background(), append([]string{"ddsonic"}, args...))
			name := strings.TrimLeft(strings.SplitN(args[0], "=", 2)[0], "-")
			if err == nil || !strings.Contains(err.Error(), "flag provided but not defined: -"+name) {
				t.Errorf("err = %v, want the unknown-option error for %s", err, name)
			}
			if started {
				t.Error("the player started")
			}
		})
	}
	for _, name := range []string{"vol", "audio-device", "eq-preset"} {
		for _, f := range ddsonicApp().Flags {
			if slices.Contains(f.Names(), name) {
				t.Errorf("%s is still a name of --%s", name, f.Names()[0])
			}
		}
	}
}

// "--device list" is refused, now that "device list" lists the devices,
// and starts nothing: a malformed config.toml, which a start would refuse
// first, is never read.
func TestDeviceListListsWithoutStarting(t *testing.T) {
	dir := shortConfigDir(t)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("this is not toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // no pactl: a listing fails, offline and fast
	for _, args := range [][]string{{"--device", "list"}, {"--device=LIST"}} {
		err := ddsonicApp().Run(context.Background(), append([]string{"ddsonic"}, args...))
		var syntax *config.SyntaxError
		if errors.As(err, &syntax) {
			t.Errorf("%q started the player: %v", args, err)
		}
		if err == nil || !strings.Contains(err.Error(), `"ddsonic device list"`) {
			t.Errorf("%q = %v, want the refusal naming device list", args, err)
		}
	}
}

// "load" is no longer a command, and "playlist play" is.
func TestPlaylistPlayReplacesLoad(t *testing.T) {
	app := ddsonicApp()
	if app.Command("load") != nil {
		t.Error("load is still a command")
	}
	pl := app.Command("playlist")
	if pl == nil || pl.Command("play") == nil {
		t.Fatal("no playlist play")
	}
	for _, kept := range []string{"list", "create", "show", "delete", "add", "export", "import"} {
		if pl.Command(kept) == nil {
			t.Errorf("playlist %s is gone", kept)
		}
	}
}

func writePlaylist(t *testing.T, name string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("DDSONIC_CONFIG_DIR"), "playlists")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[[track]]\npath = \"/music/a.mp3\"\ntitle = \"A\"\n"
	if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// "playlist play NAME" sends the running player the load operation, which
// replaces the queue with the playlist and plays it.
func TestPlaylistPlaySendsLoad(t *testing.T) {
	p := startSleepPlayer(t, `{"ok":true,"playlist":"Late Night","total":1}`)
	writePlaylist(t, "Late Night")
	out, err := runSleepCLI("playlist", "play", "Late Night")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.requests(); !slices.Equal(got, []string{`load {"playlist":"Late Night"}`}) {
		t.Errorf("requests %q", got)
	}
	if out != "Playing playlist \"Late Night\" (1 track)\n" {
		t.Errorf("printed %q", out)
	}
}

// A missing name, extra words or an unknown playlist fail before anything is
// sent, with a message that names the problem.
func TestPlaylistPlayRefusesBeforeSending(t *testing.T) {
	p := startSleepPlayer(t, `{"ok":true}`)
	writePlaylist(t, "Kept")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{nil, `usage: ddsonic playlist play "Name"`},
		{[]string{""}, `usage: ddsonic playlist play "Name"`},
		{[]string{"Kept", "extra"}, `usage: ddsonic playlist play "Name"`},
		{[]string{"Nope"}, `playlist "Nope" not found (ddsonic playlist list shows them)`},
		{[]string{"../Kept"}, `playlist "../Kept" not found`},
	} {
		_, err := runSleepCLI(append([]string{"playlist", "play"}, tt.args...)...)
		if err == nil || !strings.Contains(cliError(err), tt.want) {
			t.Errorf("playlist play %q: %v, want %q", tt.args, err, tt.want)
		}
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// With no player running, the playlist is still checked first, then the
// socket error says the player is not running.
func TestPlaylistPlayWithoutAPlayer(t *testing.T) {
	saveRetiredConfigDir(t)
	writePlaylist(t, "Kept")
	_, err := runSleepCLI("playlist", "play", "Kept")
	if err == nil || !strings.Contains(err.Error(), "is not running") {
		t.Errorf("err = %v", err)
	}
}

func TestExplicitPaths(t *testing.T) {
	app := ddsonicApp()
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{[]string{"--", "status"}, true},
		{[]string{"--shuffle", "--", "status"}, true},
		{[]string{"--volume", "-5", "--", "status"}, true},
		{[]string{"--volume=-5", "--", "load"}, true},
		{[]string{"--playlist", "--", "status"}, false}, // "--" is --playlist's value
		{[]string{"--no-shuffle", "--repeat", "all", "--", "x"}, true},
		{[]string{"status"}, false},
		{[]string{"status", "--", "x"}, false},
		{[]string{"a.mp3", "--", "status"}, false},
		{[]string{"-5", "--", "status"}, false},
		{[]string{"--", "--generate-shell-completion"}, false},
		{[]string{"--generate-shell-completion"}, false},
		{nil, false},
	} {
		if got := explicitPaths(app, tt.args); got != tt.want {
			t.Errorf("explicitPaths(%q) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

// A command word runs the command even beside a file of that name; "./word"
// and "-- word" name the file. Routed in process: a word that reaches the
// player stops at the malformed config.toml, and a command does not read it.
func TestCommandsBeforePathsAndExplicitPaths(t *testing.T) {
	dir := shortConfigDir(t)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("this is not toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	for _, name := range []string{"status", "help", "playlist"} {
		if err := os.WriteFile(filepath.Join(work, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(work)
	reachedPlayer := func(err error) bool {
		var syntax *config.SyntaxError
		return errors.As(err, &syntax)
	}
	for _, tt := range []struct {
		args   []string
		player bool
	}{
		{[]string{"status"}, false},
		{[]string{"playlist", "list"}, false},
		{[]string{"./status"}, true},
		{[]string{"--", "status"}, true},
		{[]string{"--", "help"}, true},
		{[]string{"--shuffle", "--", "playlist", "list"}, true},
		{[]string{"--volume", "-5", "--", "status"}, true},
		{[]string{"a.mp3", "status"}, true},
	} {
		err := runCLI(context.Background(), append([]string{"ddsonic"}, tt.args...))
		if got := reachedPlayer(err); got != tt.player {
			t.Errorf("%q reached the player = %v (%v), want %v", tt.args, got, err, tt.player)
		}
	}
}

// What a start resolved from its arguments is enough to play, or the error
// says, for each argument, why it gave nothing.
func TestNothingToPlay(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir("empty", 0o755))
	must(os.Mkdir("album", 0o755))
	must(os.WriteFile(filepath.Join("album", "01.mp3"), nil, 0o600))
	must(os.WriteFile(filepath.Join("album", "cover.jpg"), nil, 0o600))
	must(os.WriteFile("notes.txt", nil, 0o600))
	must(os.WriteFile("blank.m3u", []byte("#EXTM3U\n"), 0o600))

	resolveErr := func(args ...string) error {
		r, err := resolve.Args(args)
		if err != nil {
			t.Fatalf("resolve %q: %v", args, err)
		}
		return nothingToPlay(args, r, len(r.Tracks))
	}
	for _, args := range [][]string{
		nil,
		{"album"},
		{filepath.Join("album", "01.mp3"), "notes.txt"}, // a shell glob's extra files
		{filepath.Join("album", "*")},
		{"album", "empty"},
		{"http://127.0.0.1:9/live"}, // an extensionless URL is a stream
		{"http://127.0.0.1:9/list.m3u"},
	} {
		if err := resolveErr(args...); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
	for _, tt := range []struct {
		args []string
		want []string
	}{
		{[]string{"notes.txt"}, []string{`nothing to play: "notes.txt" is not an audio file or playlist`}},
		{[]string{"empty"}, []string{`nothing to play: folder "empty" has no audio files`}},
		{[]string{"blank.m3u"}, []string{`nothing to play: playlist file "blank.m3u" has no tracks`}},
		{[]string{"notes.txt", "empty"}, []string{`"notes.txt" is not an audio file or playlist`, `folder "empty" has no audio files`}},
		{[]string{filepath.Join("album", "*.flac")}, nil}, // no match: the path diagnostic, from resolve
	} {
		if tt.want == nil {
			if _, err := resolve.Args(tt.args); err == nil || !strings.Contains(err.Error(), "stat audio path") {
				t.Errorf("%q: %v", tt.args, err)
			}
			continue
		}
		err := resolveErr(tt.args...)
		for _, w := range tt.want {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("%q: %v, want %q", tt.args, err, w)
			}
		}
	}
}

// A start queue that already holds tracks, as --playlist gives, plays:
// arguments that give nothing beside it are skipped, as before #274. An
// empty start queue still gets the reasons (R1).
func TestNothingToPlayBesideAStartPlaylist(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("notes.txt", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("empty", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"notes.txt"}, {"empty"}, {"notes.txt", "empty"}} {
		r, err := resolve.Args(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := nothingToPlay(args, r, 1); err != nil {
			t.Errorf("%q beside a one-track playlist: %v", args, err)
		}
		if err := nothingToPlay(args, r, 0); err == nil || !strings.Contains(err.Error(), "nothing to play") {
			t.Errorf("%q beside an empty playlist: %v", args, err)
		}
	}
}

// The executable says why from an empty work directory, offline and with no
// config.toml, and exits 1 before any audio device is opened.
func TestBinaryStartPathsAndErrors(t *testing.T) {
	bin := builtDdsonic(t)
	configDir := shortConfigDir(t)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"notes.txt"}, `nothing to play: "notes.txt" is not an audio file or playlist`},
		{[]string{"empty"}, `nothing to play: folder "empty" has no audio files`},
		{[]string{"--", "status"}, `stat audio path "status"`},
		{[]string{"./status"}, `stat audio path "./status"`},
		{[]string{"load", "Lofi"}, `stat audio path "load"`},
		{[]string{"--vol", "2"}, "flag provided but not defined: -vol"},
		{[]string{"status"}, "ddsonic is not running"},
		{[]string{"playlist", "play", "Lofi"}, `playlist "Lofi" not found`},
	} {
		_, stderr, exit := runDdsonicIn(t, bin, configDir, work, tt.args...)
		if exit != 1 || !strings.Contains(stderr, tt.want) {
			t.Errorf("%q: exit %d, stderr %q; want exit 1 and %q", tt.args, exit, stderr, tt.want)
		}
	}
	completion, _, exit := runDdsonic(t, bin, configDir, "--", "--generate-shell-completion")
	for _, want := range []string{"--volume", "--device", "--eq", "--playlist"} {
		if exit != 0 || !strings.Contains(completion, want+":") && !strings.Contains(completion, want+"\n") {
			t.Errorf("root option completion lacks %s (exit %d):\n%s", want, exit, completion)
		}
	}
	for _, gone := range []string{"--vol:", "--vol\n", "--audio-device", "--eq-preset"} {
		if strings.Contains(completion, gone) {
			t.Errorf("root option completion offers %q", gone)
		}
	}
	sub, _, _ := runDdsonic(t, bin, configDir, "playlist", "--generate-shell-completion")
	if !strings.Contains(sub, "play:") && !strings.Contains(sub, "play\n") {
		t.Errorf("playlist completion lacks play:\n%s", sub)
	}
	root, _, _ := runDdsonic(t, bin, configDir, "--generate-shell-completion")
	if strings.Contains(root, "\nload:") || strings.HasPrefix(root, "load:") {
		t.Errorf("completion offers load:\n%s", root)
	}
}
