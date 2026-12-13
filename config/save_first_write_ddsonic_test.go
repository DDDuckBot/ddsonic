package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// absentConfig points the config folder at a scratch place that does not
// exist yet, so Save makes its first write, and returns config.toml's path.
func absentConfig(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	return filepath.Join(dir, "config.toml")
}

// configLeftovers is what the folder holds besides the lock every writer
// takes (config.toml.lock): config.toml itself or an atomic write's temp file.
func configLeftovers(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		if e.Name() != filepath.Base(path)+".lock" {
			left = append(left, e.Name())
		}
	}
	return left
}

// TestSaveFirstWriteRefusesInvalidTOML: with no config.toml, a value that
// would make the new file invalid TOML is refused as Save refuses it in an
// existing file, and no config is left behind (Report 2014b39c46cb, #302).
func TestSaveFirstWriteRefusesInvalidTOML(t *testing.T) {
	for _, value := range []string{
		"1 2",          // two values
		"",             // no value
		"abc",          // a bare word
		`"unclosed`,    // an unterminated string
		"[1, 2",        // an unterminated array
		"= 1",          // a second "="
		"1.",           // a malformed float
		"tru",          // not a bool
		"1 # c\nx = [", // a valid line, then a broken one
	} {
		t.Run(value, func(t *testing.T) {
			path := absentConfig(t)
			err := Save("volume", value)
			var syntax *SyntaxError
			if err == nil || !errors.As(err, &syntax) ||
				!strings.Contains(err.Error(), "config.toml unchanged: save would create invalid TOML") {
				t.Fatalf("Save(volume, %q) = %v, want the invalid-TOML refusal", value, err)
			}
			if left := configLeftovers(t, path); len(left) != 0 {
				t.Fatalf("refused first write left %v", left)
			}
		})
	}
}

// TestSaveFirstWriteCreatesValidTOML: a valid TOML value still creates
// config.toml on the first write, owner-only, holding just that key, and
// Load reads it back.
func TestSaveFirstWriteCreatesValidTOML(t *testing.T) {
	for _, tt := range []struct {
		key, value string
		check      func(Config) bool
	}{
		{"volume", "-5", func(c Config) bool { return c.Volume == -5 }},
		{"volume", "-2.5", func(c Config) bool { return c.Volume == -2.5 }},
		{"volume", "-1_0", func(c Config) bool { return c.Volume == -10 }},
		{"speed", "1.5e0", func(c Config) bool { return c.Speed == 1.5 }},
		{"shuffle", "true", func(c Config) bool { return c.Shuffle }},
		{"theme", `"nord"`, func(c Config) bool { return c.Theme == "nord" }},
		{"theme", `'nord'`, func(c Config) bool { return c.Theme == "nord" }},
		{"eq", "[1, 2.5, -3]", func(c Config) bool { return c.EQ == [10]float64{1, 2.5, -3} }},
		{"audio_device", "Synthetic Device 1 2", func(c Config) bool { return c.AudioDevice == "Synthetic Device 1 2" }},
	} {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			path := absentConfig(t)
			if err := Save(tt.key, tt.value); err != nil {
				t.Fatalf("Save(%s, %q) = %v", tt.key, tt.value, err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Fatalf("config.toml mode %o, want 600", perm)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(data); !strings.HasPrefix(got, tt.key+" = ") || strings.Count(got, "\n") != 1 {
				t.Fatalf("config.toml = %q, want one %s line", got, tt.key)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load after first write: %v", err)
			}
			if !tt.check(cfg) {
				t.Fatalf("Load did not read back %s = %s", tt.key, tt.value)
			}
			if left := configLeftovers(t, path); len(left) != 1 {
				t.Fatalf("folder holds %v, want config.toml only", left)
			}
		})
	}
}

// TestSaveExistingFileRefusalUnchanged is the control: in an existing valid
// file the same value was already refused and the file kept byte for byte.
func TestSaveExistingFileRefusalUnchanged(t *testing.T) {
	const body = "# synthetic\r\ntheme = \"nord\"\r\n"
	path := writeConfigFile(t, body)
	err := Save("volume", "1 2")
	if err == nil || !strings.Contains(err.Error(), "config.toml unchanged: save would create invalid TOML") {
		t.Fatalf("Save = %v, want the invalid-TOML refusal", err)
	}
	if data, _ := os.ReadFile(path); string(data) != body {
		t.Fatalf("config.toml = %q, want it unchanged", data)
	}
}
