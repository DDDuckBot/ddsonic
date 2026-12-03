package main

// ddsonic: tests for ddsonic' own subcommands.

import (
	"context"
	"errors"
	"testing"

	"github.com/bjarneo/cliamp/internal/ytretired"
)

// "ddsonic youtube", with whatever followed it when it signed in, says that
// YouTube was retired, and reads no config.
func TestYouTubeCommandSaysRetired(t *testing.T) {
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir()+"/missing")
	for _, args := range [][]string{{"youtube"}, {"youtube", "signin"}, {"youtube", "signin", "--force"}} {
		err := youtubeCommand().Run(context.Background(), args)
		if !errors.Is(err, ytretired.ErrRetired) {
			t.Errorf("%q = %v, want the retirement", args, err)
		}
	}
}
