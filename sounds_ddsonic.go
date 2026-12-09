package main

// ddsonic: Sounds on the command line (#274). "--sound NAME" starts with a
// sound from Sounds as Enter on it in the menu would: its list queued, the
// sound selected, and played as tracks given on the command line are, when
// auto-play is on. The "sound" command (cli_prefs_ddsonic.go) lists them and
// plays one in the running player. Nothing is downloaded to choose one; an
// ambient recording downloads only when it plays.

import (
	"fmt"
	"io"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// soundStart is the sound "--sound" chose: its list and its place in it.
// The zero value chose none.
type soundStart struct {
	tracks []playlist.Track
	index  int
}

func (s soundStart) chosen() bool { return len(s.tracks) > 0 }

func soundFlag() cli.Flag {
	return &cli.StringFlag{Name: "sound", Usage: "start with a sound from Sounds, by name ('" + appdir.Name + " sound list' shows them)"}
}

func listSounds(w io.Writer) error {
	list := ""
	for _, s := range library.SoundNames(offeredAmbientSounds(ambient.Endpoint)) {
		if s.List != list {
			list = s.List
			fmt.Fprintln(w, list)
		}
		fmt.Fprintf(w, "  %-14s %s\n", s.ID, s.Title)
	}
	return nil
}

// chosenSound is the sound c's "--sound" names. It is refused beside
// another choice of what plays: files or URLs, or "--playlist".
func chosenSound(c *cli.Command) (soundStart, error) {
	if !c.IsSet("sound") {
		return soundStart{}, nil
	}
	if c.Args().Len() > 0 {
		return soundStart{}, fmt.Errorf("--sound plays a sound in place of files or URLs; give one or the other")
	}
	if c.IsSet("playlist") {
		return soundStart{}, fmt.Errorf("--sound and --playlist both choose what plays; give one")
	}
	tracks, index, err := library.PickSound(c.String("sound"), offeredAmbientSounds(ambient.Endpoint))
	if err != nil {
		return soundStart{}, fmt.Errorf("--sound: %w", err)
	}
	return soundStart{tracks: tracks, index: index}, nil
}
