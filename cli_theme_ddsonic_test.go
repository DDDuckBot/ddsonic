package main

// ddsonic (#274 §10.3, Omakase IV §17.1): `ddsonic theme NAME` reports the
// theme the player actually chose, by its own name, and a name the player
// cannot find fails with an error saying so and where the names are. The
// player decides: it reads the built-in and the user's themes when asked, so
// a user theme added while it runs is found, and the command line does not
// guess.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/theme"
	"github.com/bjarneo/cliamp/ui/model"
)

// themeSaves records what the player saves to config.toml.
type themeSaves struct {
	mu     sync.Mutex
	values []string
}

func (s *themeSaves) Save(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values = append(s.values, key+"="+value)
	return nil
}

func (s *themeSaves) saved() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.values)
}

// themePlayer is the player's own model behind a loopback socket in a
// synthetic config directory. Each operation reaches the model the way the
// running player's dispatcher sends it (main.go newTUIV2Dispatcher), one at
// a time.
type themePlayer struct {
	dir   string
	saves *themeSaves
	mu    sync.Mutex
	m     model.Model
}

func startThemePlayer(t *testing.T) *themePlayer {
	t.Helper()
	p := &themePlayer{saves: &themeSaves{}}
	return startThemePlayerSaving(t, p, p.saves)
}

// startThemePlayerSaving starts p's player saving through saver.
func startThemePlayerSaving(t *testing.T, p *themePlayer, saver model.ConfigSaver) *themePlayer {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "dd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	setConfigDirEnv(t, map[string]string{appdir.ConfigDirEnv: dir, "HOME": t.TempDir()})
	p.dir = dir
	p.m = model.New(idleEngine{}, playlist.New(), nil, "", nil, theme.LoadAll(), saver)
	p.m.SetTheme("dracula")

	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	jobs := srv.JobStore()
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(ctx context.Context, req ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		job, err := jobs.CreateWithContext(ctx, req.Operation)
		if err != nil {
			return ipc.V2Result{}, &ipc.V2Error{Code: ipc.V2ErrorCodeConflict, Message: ipc.V2MessageConflict}
		}
		go func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			updated, _ := p.m.Update(model.V2RequestMsg{Request: req, Jobs: jobs, JobID: job.ID})
			p.m = updated.(model.Model)
		}()
		return ipc.V2Result{Job: &job}, nil
	}))
	srv.SetOperationRegistry(ddsonicOperations())
	return p
}

func (p *themePlayer) showing() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m.ThemeName()
}

// addUserTheme writes a theme file, as a user would, while the player runs.
func (p *themePlayer) addUserTheme(t *testing.T, file string) {
	t.Helper()
	dir := filepath.Join(p.dir, "themes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "bg = \"#101010\"\naccent = \"#33cc99\"\nbright_fg = \"#f0f0f0\"\nfg = \"#d0d0d0\"\n" +
		"green = \"#40a040\"\nyellow = \"#c0a030\"\nred = \"#c04040\"\n"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestThemeCommandPrintsTheThemeChosen(t *testing.T) {
	p := startThemePlayer(t)
	p.addUserTheme(t, "Synthetic Mint.toml")
	for _, tc := range []struct{ asked, want string }{
		{"nord", "nord"},
		{"NORD", "nord"},
		{"Tokyo-Night", "tokyo-night"},
		{"default", theme.DefaultName},
		{"DEFAULT - terminal colors", theme.DefaultName},
		{"synthetic mint", "Synthetic Mint"},
	} {
		out, err := runSoundsCLI(t, "theme", tc.asked)
		if err != nil {
			t.Errorf("theme %q: %v", tc.asked, err)
			continue
		}
		if want := "Theme: " + tc.want + "\n"; out != want {
			t.Errorf("theme %q printed %q, want %q", tc.asked, out, want)
		}
		if got := p.showing(); got != tc.want {
			t.Errorf("theme %q: the player shows %q, want %q", tc.asked, got, tc.want)
		}
	}
}

func TestThemeCommandRefusesANameThePlayerCannotFind(t *testing.T) {
	p := startThemePlayer(t)
	out, err := runSoundsCLI(t, "theme", "Bogus Theme")
	if err == nil {
		t.Fatalf("theme \"Bogus Theme\" succeeded, printing %q", out)
	}
	want := `theme "Bogus Theme" not found; "` + appdir.Name + ` theme list" shows them`
	if got := cliError(err); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if out != "" {
		t.Errorf("printed %q on failure", out)
	}
	if got := p.showing(); got != "dracula" {
		t.Errorf("the player shows %q after the refusal, want dracula", got)
	}
	if got := p.saves.saved(); len(got) != 0 {
		t.Errorf("saved %q after the refusal", got)
	}
}

// The executable itself: what it prints, where, and how it exits.
func TestBinaryThemeCommandFeedback(t *testing.T) {
	bin := builtDdsonic(t)
	p := startThemePlayer(t)

	stdout, stderr, exit := runDdsonic(t, bin, p.dir, "theme", "NORD")
	if exit != 0 || stdout != "Theme: nord\n" || stderr != "" {
		t.Errorf("theme NORD = exit %d, stdout %q, stderr %q; want exit 0 and \"Theme: nord\"", exit, stdout, stderr)
	}

	stdout, stderr, exit = runDdsonic(t, bin, p.dir, "theme", "Bogus Theme")
	want := `theme "Bogus Theme" not found; "` + appdir.Name + " theme list\" shows them\n"
	if exit != 1 || stdout != "" || stderr != want {
		t.Errorf("theme \"Bogus Theme\" = exit %d, stdout %q, stderr %q; want exit 1 and %q", exit, stdout, stderr, want)
	}
	if got := p.showing(); got != "nord" {
		t.Errorf("the player shows %q, want nord", got)
	}
	if got := p.saves.saved(); !slices.Equal(got, []string{`theme="nord"`}) {
		t.Errorf("saved %q, want only the nord choice", got)
	}
}

// The operation's own reply names the theme chosen, in the field the
// state snapshot already uses, for any IPC client.
func TestThemeOperationRepliesWithTheThemeChosen(t *testing.T) {
	startThemePlayer(t)
	resp, err := ipcSend("theme", ipc.Request{Name: "NORD"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(resp)
	if resp.Theme == nil || resp.Theme.Name != "nord" || resp.Theme.BG == "" {
		t.Errorf("reply = %s; want the nord theme and its colors", raw)
	}
	if !strings.Contains(string(raw), `"ok":true`) {
		t.Errorf("reply = %s; want ok", raw)
	}
}
