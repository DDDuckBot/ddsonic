package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLyrionConfigIsSet(t *testing.T) {
	tests := []struct {
		name string
		cfg  LyrionConfig
		want bool
	}{
		{"url only", LyrionConfig{URL: "http://nas.local:9000"}, true},
		{"url with credentials", LyrionConfig{URL: "http://nas.local:9000", User: "bob", Password: "pw"}, true},
		{"empty", LyrionConfig{}, false},
		{"credentials without url", LyrionConfig{User: "bob", Password: "pw"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.IsSet(); got != tt.want {
				t.Errorf("IsSet() = %v, want %v", got, tt.want)
			}
		})
	}
}

// writeConfig writes data as the user's config.toml inside a temporary HOME.
func writeLyrionConfig(t *testing.T, data string) Config {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	return cfg
}

func TestLoadLyrionAbsent(t *testing.T) {
	cfg := writeLyrionConfig(t, "theme = \"\"\n")
	if cfg.Lyrion.IsSet() {
		t.Error("IsSet() = true with no [lyrion] section")
	}
}
