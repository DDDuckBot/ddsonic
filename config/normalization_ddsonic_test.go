package config

// ddsonic (#261 §14): Settings → Playback → Volume Normalization is the root
// volume_normalization: "off" (the default), "track" or "album".

import "testing"

// The three modes load, quoted as written or not, any case; anything else
// keeps Off.
func TestVolumeNormalizationLoads(t *testing.T) {
	if got := defaultDdsonicConfig().VolumeNormalization; got != NormalizationOff {
		t.Errorf("default = %q, want off", got)
	}
	for _, tt := range []struct{ text, want string }{
		{`volume_normalization = "track"`, NormalizationTrack},
		{`volume_normalization = "album"`, NormalizationAlbum},
		{`volume_normalization = "Album"`, NormalizationAlbum},
		{`volume_normalization = "off"`, NormalizationOff},
		{`volume_normalization = "loud"`, NormalizationOff},
		{`volume_normalization = true`, NormalizationOff},
		{`volume_normalization = ""`, NormalizationOff},
	} {
		if got := loadText(t, tt.text+"\n").Ddsonic.VolumeNormalization; got != tt.want {
			t.Errorf("%s: loaded %q, want %q", tt.text, got, tt.want)
		}
	}
}

// Saving writes the root entry alone, the rest of the file kept, and the
// next launch reads it. An unknown mode is refused and nothing is written.
func TestVolumeNormalizationSaves(t *testing.T) {
	path := writeConfigFile(t, "# mine\nvolume = -3 # quiet\n[radio]\ncountry = \"DE\"\n")
	if err := SaveVolumeNormalization(NormalizationAlbum); err != nil {
		t.Fatal(err)
	}
	want := "# mine\nvolume = -3 # quiet\nvolume_normalization = \"album\"\n[radio]\ncountry = \"DE\"\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Ddsonic.VolumeNormalization != NormalizationAlbum {
		t.Errorf("next launch: %q, want album", cfg.Ddsonic.VolumeNormalization)
	}
	if err := SaveVolumeNormalization("loud"); err == nil {
		t.Error(`SaveVolumeNormalization("loud") saved`)
	}
	if got := readFile(t, path); got != want {
		t.Errorf("a refused save changed the file:\n%s", got)
	}
	if err := SaveVolumeNormalization(NormalizationOff); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "# mine\nvolume = -3 # quiet\nvolume_normalization = \"off\"\n[radio]\ncountry = \"DE\"\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
