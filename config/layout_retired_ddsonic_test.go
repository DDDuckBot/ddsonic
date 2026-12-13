package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ddsonic (#302, owner comment 7676562171): the six legacy layout keys are
// retired. A file that still has them is read as if they were not there,
// whatever their values, and ddsonic never rewrites them: the frame keeps its
// 3-column, 1-row padding and the layout its defaults.

// retiredLayoutLines are the retired keys, each with a value that changed
// the layout before they were retired.
var retiredLayoutLines = []string{
	"simplified = true",
	"expanded = true",
	"hide_settings_pane = true",
	"show_metadata = true",
	"padding_horizontal = 7",
	"padding_vertical = 4",
}

// unrelatedLines are settings the retirement must leave in effect.
const unrelatedLines = "# Synthetic profile: unrelated settings stay in effect\n" +
	"volume = -9\n" +
	"vis_rows = 12\n" +
	"key_hints = \"minimal\"\n" +
	"theme = \"Nord\"\n"

func writeLegacyLayoutConfig(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadBody(t *testing.T, body string) Config {
	t.Helper()
	path := writeLegacyLayoutConfig(t, body)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != body {
		t.Fatalf("Load changed the file (err %v):\n%s\nwant:\n%s", err, got, body)
	}
	return cfg
}

func TestRetiredLayoutKeysHaveNoEffect(t *testing.T) {
	want := loadBody(t, unrelatedLines)
	if want.Volume != -9 || want.VisRows != 12 || want.Ddsonic.KeyHints != "minimal" || want.Theme != "Nord" {
		t.Fatalf("the unrelated settings did not load: %+v", want)
	}
	values := [][]string{
		retiredLayoutLines,
		{"simplified = \"true\"", "expanded = \"true\"", "hide_settings_pane = \"true\"", "show_metadata = \"true\"", "padding_horizontal = \"0\"", "padding_vertical = \"0\""},
		{"simplified = false", "expanded = false", "hide_settings_pane = false", "show_metadata = false", "padding_horizontal = 3", "padding_vertical = 1"},
		{"simplified = 1", "expanded = \"yes\"", "hide_settings_pane = [true]", "show_metadata = 0", "padding_horizontal = -4", "padding_vertical = 99"},
	}
	for _, set := range values {
		for _, placement := range []string{"before", "after"} {
			legacy := strings.Join(set, "\n") + "\n"
			body := legacy + unrelatedLines
			if placement == "after" {
				body = unrelatedLines + legacy + "\n[radio]\ncountry = \"no\"\n"
			}
			t.Run(placement+"/"+set[0], func(t *testing.T) {
				clean := want
				if placement == "after" {
					clean = loadBody(t, unrelatedLines+"\n[radio]\ncountry = \"no\"\n")
				}
				if got := loadBody(t, body); !reflect.DeepEqual(got, clean) {
					t.Errorf("legacy layout keys changed the config:\n got %+v\nwant %+v", got, clean)
				}
			})
		}
	}
}

// Saves that settings make, controlled reads and the setup's own saves change
// their line alone: the retired lines stay byte for byte as written.
func TestRetiredLayoutKeysSurviveIndependentSaves(t *testing.T) {
	legacy := "# Legacy layout, kept as written\n" + strings.Join(retiredLayoutLines, "\n") + "\n"
	body := legacy + unrelatedLines + "\n[radio]\ncountry = \"no\"\n"
	path := writeLegacyLayoutConfig(t, body)
	for _, save := range []struct{ key, value, old, new string }{
		{"volume", "-7", "volume = -9\n", "volume = -7\n"},
		{"key_hints", `"off"`, "key_hints = \"minimal\"\n", "key_hints = \"off\"\n"},
		{"theme", `"Default"`, "theme = \"Nord\"\n", "theme = \"Default\"\n"},
	} {
		if err := Save(save.key, save.value); err != nil {
			t.Fatalf("Save(%s): %v", save.key, err)
		}
		body = strings.Replace(body, save.old, save.new, 1)
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != body {
			t.Fatalf("after Save(%s) the file is:\n%s\nwant:\n%s", save.key, got, body)
		}
		if _, err := Load(); err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Fatalf("Load after Save(%s) changed the file:\n%s", save.key, got)
		}
	}
	if !strings.HasPrefix(body, legacy) {
		t.Fatalf("the legacy lines moved:\n%s", body)
	}
}
