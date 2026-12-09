package main

// ddsonic: config, sign-ins, the control socket and playlists all live in the
// one config directory, DDSONIC_CONFIG_DIR when set. cliamp's
// CLIAMP_CONFIG_DIR is not read: a cliamp setup beside it is neither used,
// copied nor moved.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/local"
	"github.com/bjarneo/cliamp/external/qobuz"
	"github.com/bjarneo/cliamp/external/spotify"
	"github.com/bjarneo/cliamp/external/tidal"
	"github.com/bjarneo/cliamp/ipc"
)

func TestConfigDirConsumersAgreeAndIgnoreCliamp(t *testing.T) {
	own := shortConfigDir(t) // DDSONIC_CONFIG_DIR, with HOME and XDG_CONFIG_HOME emptied
	cliamp := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", cliamp)
	t.Setenv("HOME", t.TempDir())

	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(own, "config.toml"), "volume = -7\n")
	write(filepath.Join(own, "playlists", "ours.toml"), "")
	write(filepath.Join(cliamp, "config.toml"), "volume = -2\n")
	write(filepath.Join(cliamp, "playlists", "theirs.toml"), "")
	write(filepath.Join(cliamp, "spotify_credentials.json"), "{}")
	cliampBefore := tree(t, cliamp)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Volume != -7 {
		t.Errorf("config volume = %v, want -7 from DDSONIC_CONFIG_DIR, not cliamp's -2", cfg.Volume)
	}

	if got, want := ipc.DefaultSocketPath(), filepath.Join(own, socketFile); got != want {
		t.Errorf("socket = %q, want %q", got, want)
	}
	for name, credsPath := range map[string]func() (string, error){
		"spotify": spotify.CredsPath, "tidal": tidal.CredsPath, "qobuz": qobuz.CredsPath,
	} {
		if got, err := credsPath(); err != nil || filepath.Dir(got) != own {
			t.Errorf("%s credentials = %q, %v; want a file in %q", name, got, err, own)
		}
	}

	lists, err := local.New().Playlists()
	if err != nil {
		t.Fatalf("Playlists: %v", err)
	}
	var names []string
	for _, l := range lists {
		names = append(names, l.Name)
	}
	if !slices.Contains(names, "ours") || slices.Contains(names, "theirs") {
		t.Errorf("playlists = %q, want ours and not cliamp's theirs", names)
	}

	if after := tree(t, cliamp); !slices.Equal(after, cliampBefore) {
		t.Errorf("the cliamp directory changed:\nbefore %q\nafter  %q", cliampBefore, after)
	}
	for _, p := range tree(t, own) {
		if p == "spotify_credentials.json" || p == filepath.Join("playlists", "theirs.toml") {
			t.Errorf("%s was copied from the cliamp directory", p)
		}
	}
}

// tree lists the files and folders under dir, relative to it.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out = append(out, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
