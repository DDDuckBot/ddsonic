package appdir

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDir(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		want        func(tempDir string) string
		windowsOnly bool
	}{
		{
			name: "home config",
			env:  map[string]string{ConfigDirEnv: "", "XDG_CONFIG_HOME": "", "APPDATA": "", "HOME": "TEMPDIR"},
			want: func(tmp string) string { return filepath.Join(tmp, ".config", Name) },
		},
		{
			name: "xdg config",
			env:  map[string]string{ConfigDirEnv: "", "HOME": "", "APPDATA": "", "XDG_CONFIG_HOME": "TEMPDIR"},
			want: func(tmp string) string { return filepath.Join(tmp, Name) },
		},
		{
			name:        "appdata on windows when home missing",
			windowsOnly: true,
			env:         map[string]string{ConfigDirEnv: "", "XDG_CONFIG_HOME": "", "HOME": "", "APPDATA": "TEMPDIR"},
			want:        func(tmp string) string { return filepath.Join(tmp, Name) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.windowsOnly && runtime.GOOS != "windows" {
				t.Skip("Windows-specific fallback")
			}
			var tempDir string
			for k, v := range tt.env {
				if v == "TEMPDIR" {
					tempDir = t.TempDir()
					t.Setenv(k, tempDir)
				} else {
					t.Setenv(k, v)
				}
			}
			got, err := Dir()
			if err != nil {
				t.Fatalf("Dir() error: %v", err)
			}
			want := tt.want(tempDir)
			if got != want {
				t.Fatalf("Dir() = %q, want %q", got, want)
			}
		})
	}
}

func TestPluginDir(t *testing.T) {
	t.Setenv(ConfigDirEnv, "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	t.Setenv("HOME", t.TempDir())

	dir, err := PluginDir()
	if err != nil {
		t.Fatalf("PluginDir() error: %v", err)
	}

	if !strings.HasSuffix(dir, filepath.Join(Name, "plugins")) {
		t.Fatalf("PluginDir() = %q, expected to end with ddsonic/plugins", dir)
	}
}

func TestPluginDirIsSubdirOfDir(t *testing.T) {
	t.Setenv(ConfigDirEnv, "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	t.Setenv("HOME", t.TempDir())

	base, _ := Dir()
	plugin, _ := PluginDir()

	if !strings.HasPrefix(plugin, base) {
		t.Fatalf("PluginDir %q should be under Dir %q", plugin, base)
	}
}

// ddsonic: the config directory comes from DDSONIC_CONFIG_DIR, then
// XDG_CONFIG_HOME, then HOME, under go test as in the shipped binary.
// cliamp's CLIAMP_CONFIG_DIR is not read at all: exporting it for cliamp
// never moves ddsonic's config, credentials, socket or playlists.
func TestConfigDirOrder(t *testing.T) {
	home, xdg, own := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", "")
	for _, tt := range []struct {
		name, cliamp, ddsonic, xdg, want string
	}{
		{"DDSONIC_CONFIG_DIR first", "", own, xdg, own},
		{"then XDG_CONFIG_HOME", "", "", xdg, filepath.Join(xdg, Name)},
		{"then HOME", "", "", "", filepath.Join(home, ".config", Name)},
		{"CLIAMP_CONFIG_DIR is not read, with HOME", "/cliamp-cfg", "", "", filepath.Join(home, ".config", Name)},
		{"CLIAMP_CONFIG_DIR is not read, with XDG_CONFIG_HOME", "/cliamp-cfg", "", xdg, filepath.Join(xdg, Name)},
		{"CLIAMP_CONFIG_DIR is not read, with DDSONIC_CONFIG_DIR", "/cliamp-cfg", own, xdg, own},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLIAMP_CONFIG_DIR", tt.cliamp)
			t.Setenv(ConfigDirEnv, tt.ddsonic)
			t.Setenv("XDG_CONFIG_HOME", tt.xdg)
			if got, err := Dir(); err != nil || got != tt.want {
				t.Errorf("Dir() = %q, %v; want %q", got, err, tt.want)
			}
			if got, _ := PluginDir(); got != filepath.Join(tt.want, "plugins") {
				t.Errorf("PluginDir() = %q, want it under %q", got, tt.want)
			}
		})
	}
}

// ddsonic: the catalog lives in DataDir.
func TestLibraryDBPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, _ := LibraryDBPath(); got != filepath.Join(home, ".local", "share", Name, "library.db") {
		t.Errorf("LibraryDBPath() = %q, want it under DataDir", got)
	}
}
