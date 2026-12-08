package main

// ddsonic: Sounds on the command line (#274). "--sound NAME" starts with a
// sound from Sounds as Enter on it in the menu would: its list queued, the
// sound selected, and played as tracks given on the command line are, when
// auto-play is on. "--sound list" names the sounds, and "remote sound NAME"
// plays one in the running player. Nothing is downloaded
// to choose one; an ambient recording downloads only when it plays.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/ipc"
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
	return &cli.StringFlag{Name: "sound", Usage: "start with a sound from Sounds, by name ('list' to show them)"}
}

// withSoundList answers "--sound list" before action, which starts the
// player.
func withSoundList(action cli.ActionFunc) cli.ActionFunc {
	return func(ctx context.Context, c *cli.Command) error {
		if c.IsSet("sound") && strings.EqualFold(strings.TrimSpace(c.String("sound")), "list") {
			return listSounds(c.Root().Writer)
		}
		return action(ctx, c)
	}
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

// remoteSoundCommand is "remote sound NAME": the running player plays the
// sound through the v2 track.play operation, as it plays any supplied
// track. The name is checked here, so a wrong one sends nothing.
func remoteSoundCommand() *cli.Command {
	return &cli.Command{
		Name:      "sound",
		Usage:     "play a sound from Sounds in the running player ('" + appdir.Name + " --sound list' shows them)",
		ArgsUsage: "<name>",
		Action: func(ctx context.Context, c *cli.Command) error {
			if c.Args().Len() != 1 {
				return fmt.Errorf("usage: %s remote sound <name>", appmeta.ClientName())
			}
			tracks, index, err := library.PickSound(c.Args().First(), offeredAmbientSounds(ambient.Endpoint))
			if err != nil {
				return err
			}
			t := tracks[index]
			params, err := json.Marshal(map[string]ipc.TrackInfo{"track": {Path: t.Path, Title: t.Title, Album: t.Album, Realtime: t.Realtime}})
			if err != nil {
				return err
			}
			response, err := ipc.SendV2(ipc.DefaultSocketPath(), ipc.V2Request{
				ID:        json.RawMessage(`"cliamp"`),
				Method:    "operation.submit",
				Operation: "track.play",
				Params:    params,
			})
			if err != nil {
				return userIPCError(err)
			}
			if err := v2ResponseError(response); err != nil {
				return err
			}
			if response.Job != nil {
				if response, err = waitForV2Job(ctx, response.Job.ID); err != nil {
					return err
				}
			}
			return printV2Response(response)
		},
	}
}
