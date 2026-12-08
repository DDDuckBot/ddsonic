package config

// ddsonic: SaveArtwork, the Settings menu's write of [ddsonic] artwork.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveArtworkKeepsTheRestOfTheFile(t *testing.T) {
	for _, tt := range []struct{ name, initial, want string }{
		{"replaced in place, comments and other keys kept",
			"# mine\ntheme = \"nord\" # dark\n\n[DDSONIC] # fork\nborder = false\nartwork = true # pictures\n# end\n[radio]\ncountry = \"DE\"\nmystery = 1\n",
			"# mine\ntheme = \"nord\" # dark\n\n[DDSONIC] # fork\nborder = false\nartwork = false # pictures\n# end\n[radio]\ncountry = \"DE\"\nmystery = 1\n"},
		{"added to the section",
			"volume = -3\n[ddsonic]\nborder = false\n\n[unknown]\nx = 1\n",
			// after the section's last line, as every section write adds a key
			"volume = -3\n[ddsonic]\nborder = false\n\nartwork = false\n[unknown]\nx = 1\n"},
		{"a section added",
			"# only this\nshuffle = true\n",
			"# only this\nshuffle = true\n\n[ddsonic]\nartwork = false"},
		{"a dotted key replaced where it is",
			"ddsonic.artwork = true\nvolume = 1\n",
			"ddsonic.artwork = false\nvolume = 1\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			if err := SaveArtwork(false); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
			cfg, err := Load()
			if err != nil || cfg.Ddsonic.Artwork {
				t.Errorf("Load = artwork %v, err %v; want false", cfg.Ddsonic.Artwork, err)
			}
		})
	}
}

func TestSaveArtworkOnAgain(t *testing.T) {
	path := writeConfigFile(t, "[ddsonic]\nartwork = false\n")
	if err := SaveArtwork(true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "[ddsonic]\nartwork = true\n" {
		t.Errorf("got\n%s", got)
	}
}

func TestSaveArtworkWithoutAFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	if err := SaveArtwork(false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "config.toml")); string(got) != "[ddsonic]\nartwork = false\n" {
		t.Errorf("got\n%s", got)
	}
}

func TestSaveArtworkRefusalsLeaveTheFile(t *testing.T) {
	for _, tt := range []struct{ name, initial string }{
		{"an inline table", "ddsonic = { artwork = true }\n"},
		{"a save that would break the file", "ddsonic = \"mine\"\n[radio]\ncountry = \"DE\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			err := SaveArtwork(false)
			if err == nil {
				t.Fatal("saved")
			}
			var inline *InlineTableError
			if tt.name == "an inline table" && !errors.As(err, &inline) {
				t.Errorf("err = %v, want the inline table refused", err)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.initial {
				t.Errorf("the file changed:\n%s", got)
			}
		})
	}
}

// SaveMetadataEnrichment writes [ddsonic] metadata_enrichment alone, through
// the same section writer as SaveArtwork: the rest of the file is kept,
// comments included, and an inline table is refused.
func TestSaveMetadataEnrichmentKeepsTheRestOfTheFile(t *testing.T) {
	path := writeConfigFile(t, "# mine\n[ddsonic]\nartwork = false # pictures\n# metadata_enrichment = false\n[radio]\ncountry = \"DE\"\n")
	if err := SaveMetadataEnrichment(true); err != nil {
		t.Fatal(err)
	}
	want := "# mine\n[ddsonic]\nartwork = false # pictures\n# metadata_enrichment = false\nmetadata_enrichment = true\n[radio]\ncountry = \"DE\"\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if cfg, err := Load(); err != nil || !cfg.Ddsonic.MetadataEnrichment || cfg.Ddsonic.Artwork {
		t.Errorf("Load = enrichment %v, artwork %v, err %v; want true, false", cfg.Ddsonic.MetadataEnrichment, cfg.Ddsonic.Artwork, err)
	}
	if err := SaveMetadataEnrichment(false); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.Ddsonic.MetadataEnrichment {
		t.Errorf("off again: Load = enrichment %v, err %v", cfg.Ddsonic.MetadataEnrichment, err)
	}

	inline := writeConfigFile(t, "ddsonic = { metadata_enrichment = false }\n")
	var refused *InlineTableError
	if err := SaveMetadataEnrichment(true); !errors.As(err, &refused) {
		t.Errorf("err = %v, want the inline table refused", err)
	}
	if got, _ := os.ReadFile(inline); string(got) != "ddsonic = { metadata_enrichment = false }\n" {
		t.Errorf("the file changed:\n%s", got)
	}
}
