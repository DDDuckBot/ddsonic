package config

import (
	"fmt"
	"reflect"
	"testing"
)

// TestLoadListSettings: a list setting written as a TOML array of strings is
// read element by element, each entry as decoded, so a comma, a quote or
// whitespace inside an entry is part of it (#211). A plain string keeps its
// comma-separated reading.
func TestLoadListSettings(t *testing.T) {
	settings := []struct {
		section, key string
		get          func(Config) []string
	}{
		{"plex", "libraries", func(c Config) []string { return c.Plex.Libraries }},
		{"audiobookshelf", "libraries", func(c Config) []string { return c.Audiobookshelf.Libraries }},
		{"mixcloud", "styles", func(c Config) []string { return c.Mixcloud.Styles }},
		{"ddsonic", "youtube_playlists", func(c Config) []string { return c.Ddsonic.YouTubePlaylists }},
	}
	forms := []struct {
		name, value string
		want        []string
	}{
		{"array", `["Rock, Pop", "Say \"Hi\"", "  spaced  ", "'single'"]`,
			[]string{"Rock, Pop", `Say "Hi"`, "  spaced  ", "'single'"}},
		{"plain string", `"Rock, Pop"`, []string{"Rock", "Pop"}},
	}
	for _, s := range settings {
		for _, f := range forms {
			t.Run(s.section+"."+s.key+"/"+f.name, func(t *testing.T) {
				writeConfigFile(t, fmt.Sprintf("[%s]\n%s = %s\n", s.section, s.key, f.value))
				cfg, err := Load()
				if err != nil {
					t.Fatal(err)
				}
				if got := s.get(cfg); !reflect.DeepEqual(got, f.want) {
					t.Errorf("got %q, want %q", got, f.want)
				}
			})
		}
	}
}
