package model

// ddsonic: the theme operation (`ddsonic theme NAME`, and a desktop theme
// switcher calling it) accepts every name the operation's list shows,
// Default included, and saves the theme's own name. A name it cannot find
// changes nothing: not the theme showing, not the list, not config.toml.

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/theme"
)

// builtinThemesOnly points the config directory at an empty one, so the
// themes on offer are the built-in ones alone.
func builtinThemesOnly(t *testing.T) {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	t.Cleanup(func() { applyThemeAll(theme.Default()) })
}

// themeOperation runs the theme operation as the IPC server does.
func themeOperation(t *testing.T, m *Model, name string) ipc.Job {
	t.Helper()
	jobs := ipc.NewJobStore()
	job, err := jobs.Create("theme")
	if err != nil {
		t.Fatal(err)
	}
	params, _ := json.Marshal(ipc.Request{Name: name})
	updated, _ := m.Update(V2RequestMsg{
		Request: ipc.V2Request{Operation: "theme", Params: params},
		Jobs:    jobs,
		JobID:   job.ID,
	})
	*m = updated.(Model)
	done, ok := jobs.Get(job.ID)
	if !ok {
		t.Fatalf("theme %q: no job", name)
	}
	return done
}

func newThemeModel(themes []theme.Theme, saver ConfigSaver) Model {
	return New(&playbackFakeEngine{}, playlist.New(), nil, "", nil, themes, saver)
}

type failingConfigSaver struct{ calls int }

func (s *failingConfigSaver) Save(string, string) error {
	s.calls++
	return errors.New("config.toml unchanged: synthetic refusal")
}

func TestThemeOperationAcceptsEveryListedName(t *testing.T) {
	builtinThemesOnly(t)
	saver := &recordingConfigSaver{}
	m := newThemeModel(theme.LoadAll(), saver)

	listed := themeOperation(t, &m, "list")
	var list ipc.Response
	if err := json.Unmarshal(listed.Result, &list); err != nil || listed.State != ipc.JobSucceeded {
		t.Fatalf("list = %+v (%v)", listed, err)
	}
	if len(list.Items) != 23 || list.Items[0] != "Default - Terminal colors" {
		t.Fatalf("list = %q; want Default and the 22 built-in themes", list.Items)
	}
	for _, name := range list.Items {
		saver.values = nil
		if job := themeOperation(t, &m, name); job.State != ipc.JobSucceeded {
			t.Errorf("theme %q = %s %+v; want it applied", name, job.State, job.Error)
			continue
		}
		if got := m.ThemeName(); got != name {
			t.Errorf("theme %q: showing %q", name, got)
		}
		want := fmt.Sprintf("%q", name)
		if name == theme.DefaultName {
			want = `""`
		}
		if got := saver.values["theme"]; got != want {
			t.Errorf("theme %q: saved %s, want %s", name, got, want)
		}
	}
}

func TestThemeOperationSavesTheThemeName(t *testing.T) {
	builtinThemesOnly(t)
	for _, tc := range []struct{ asked, showing, saved string }{
		// The names a desktop theme switcher passes.
		{"tokyo-night", "tokyo-night", `"tokyo-night"`},
		{"catppuccin-latte", "catppuccin-latte", `"catppuccin-latte"`},
		// Any case finds the theme; its own name is saved.
		{"NORD", "nord", `"nord"`},
		// Every name Default goes by is saved as no theme.
		{"default", theme.DefaultName, `""`},
		{"Default", theme.DefaultName, `""`},
		{"default - terminal colors", theme.DefaultName, `""`},
	} {
		saver := &recordingConfigSaver{}
		m := newThemeModel(theme.LoadAll(), saver)
		m.SetTheme("dracula")
		job := themeOperation(t, &m, tc.asked)
		if job.State != ipc.JobSucceeded {
			t.Errorf("theme %q = %s %+v", tc.asked, job.State, job.Error)
			continue
		}
		var reply ipc.Response
		if err := json.Unmarshal(job.Result, &reply); err != nil || reply.Theme == nil || reply.Theme.Name != tc.showing {
			t.Errorf("theme %q replied %s; want the theme %q", tc.asked, job.Result, tc.showing)
		}
		if got := m.ThemeName(); got != tc.showing {
			t.Errorf("theme %q: showing %q, want %q", tc.asked, got, tc.showing)
		}
		if got := saver.values["theme"]; got != tc.saved {
			t.Errorf("theme %q: saved %s, want %s", tc.asked, got, tc.saved)
		}
	}
}

func TestThemeOperationUnknownNameChangesNothing(t *testing.T) {
	builtinThemesOnly(t)
	// A custom theme the player started with whose file has since gone: a
	// reload no longer finds it, and it sorts first.
	gone := theme.Theme{Name: "Aaa Gone", Accent: "#000000", BrightFG: "#ffffff", FG: "#111111", Green: "#00ff00", Yellow: "#ffff00", Red: "#ff0000"}
	for _, current := range []string{"Aaa Gone", "nord", theme.DefaultName} {
		saver := &recordingConfigSaver{}
		m := newThemeModel(append([]theme.Theme{gone}, theme.LoadAll()...), saver)
		if !m.SetTheme(current) {
			t.Fatalf("SetTheme(%q) = false", current)
		}
		for _, asked := range []string{"No Such Theme", "Default - Terminal", " nord"} {
			job := themeOperation(t, &m, asked)
			if job.State != ipc.JobFailed || job.Error == nil || job.Error.Code != ipc.V2ErrorCodeNotFound {
				t.Errorf("current %q, theme %q = %s %+v; want not found", current, asked, job.State, job.Error)
			}
			if got := m.ThemeName(); got != current {
				t.Errorf("current %q, theme %q: now showing %q", current, asked, got)
			}
			if v, saved := saver.values["theme"]; saved {
				t.Errorf("current %q, theme %q: saved %s", current, asked, v)
			}
		}
	}
}

func TestThemeOperationReportsAFailedSave(t *testing.T) {
	builtinThemesOnly(t)
	saver := &failingConfigSaver{}
	m := newThemeModel(theme.LoadAll(), saver)
	job := themeOperation(t, &m, "nord")
	if job.State != ipc.JobFailed || job.Error == nil {
		t.Fatalf("theme nord with a refused save = %s %+v; want failed", job.State, job.Error)
	}
	if saver.calls != 1 {
		t.Errorf("save calls = %d, want 1", saver.calls)
	}
}

// The legacy ThemeMsg (headless daemon dispatch shape) follows the same rules.
func TestThemeMessageFollowsTheOperation(t *testing.T) {
	builtinThemesOnly(t)
	send := func(m *Model, name string) ipc.Response {
		reply := make(chan ipc.Response, 1)
		updated, _ := m.Update(ipc.ThemeMsg{Name: name, Reply: reply})
		*m = updated.(Model)
		return <-reply
	}

	saver := &recordingConfigSaver{}
	m := newThemeModel(theme.LoadAll(), saver)
	m.SetTheme("nord")
	if r := send(&m, theme.DefaultName); !r.OK || m.ThemeName() != theme.DefaultName || saver.values["theme"] != `""` {
		t.Errorf("ThemeMsg Default = %+v, showing %q, saved %s", r, m.ThemeName(), saver.values["theme"])
	}
	if r := send(&m, "TOKYO-NIGHT"); !r.OK || saver.values["theme"] != `"tokyo-night"` {
		t.Errorf("ThemeMsg TOKYO-NIGHT = %+v, saved %s", r, saver.values["theme"])
	}
	saver.values = nil
	if r := send(&m, "No Such Theme"); r.OK || m.ThemeName() != "tokyo-night" || saver.values != nil {
		t.Errorf("ThemeMsg unknown = %+v, showing %q, saved %v", r, m.ThemeName(), saver.values)
	}

	failing := &failingConfigSaver{}
	m = newThemeModel(theme.LoadAll(), failing)
	if r := send(&m, "nord"); r.OK || r.Error == "" {
		t.Errorf("ThemeMsg with a refused save = %+v; want the refusal reported", r)
	}
}

// Startup applies the configured theme, or a --start-theme override, with
// SetTheme. It saves nothing, whatever the name.
func TestStartupThemeSavesNothing(t *testing.T) {
	builtinThemesOnly(t)
	for _, tc := range []struct {
		name, showing string
		found         bool
	}{
		{"nord", "nord", true},
		{"Tokyo-Night", "tokyo-night", true},
		{theme.DefaultName, theme.DefaultName, true},
		{"default", theme.DefaultName, true},
		// A configured custom theme whose file is gone: Default shows.
		{"My Custom", theme.DefaultName, false},
	} {
		saver := &recordingConfigSaver{}
		m := newThemeModel(theme.LoadAll(), saver)
		if got := m.SetTheme(tc.name); got != tc.found {
			t.Errorf("SetTheme(%q) = %v, want %v", tc.name, got, tc.found)
		}
		if got := m.ThemeName(); got != tc.showing {
			t.Errorf("SetTheme(%q): showing %q, want %q", tc.name, got, tc.showing)
		}
		if saver.values != nil {
			t.Errorf("SetTheme(%q) saved %v", tc.name, saver.values)
		}
	}
}
