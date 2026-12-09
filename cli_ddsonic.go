package main

// ddsonic: the command-line surface ddsonic 1.0 ships (docs/ddsonic/cli-audit.md).
// Upstream's buildApp stays whole, so its tests and merges keep working;
// ddsonicApp takes out what ddsonic doesn't support and rewords what it words
// differently. main runs ddsonicApp through one tagged line.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/ipc"
)

// Removed for 1.0 by the owner (2026-10-01): the hidden providers' commands
// go, and so do the daemon and layout flags. Until #274 (2026-12) removed
// commands stayed as hidden stubs that refused their word; now the word goes
// to the player as any other word does, a FILE argument, so a file or
// folder of that name plays and a missing one gets the path diagnostic.
// buildApp no longer lists the commands whose code ddsonic removed (mono,
// open, plugins, protocol, radio, upgrade, youtube, and load, which
// "playlist play" replaced with no alias); qobuz and tidal are
// upstream's and are taken out here. --mono is gone from buildApp too.
var (
	removedCommands = []string{"qobuz", "tidal"}
	removedFlags    = []string{"daemon", "expanded", "simplified"}
)

// errTrackSaveRetired is the answer to "remote call save": Track Save, which
// copied the current track into a downloads folder, was retired (owner,
// 2026-12). The player no longer offers the save operation.
var errTrackSaveRetired = errors.New("the Track Save operation was retired from " + appdir.Name)

// sourceSHA is the commit a release build was made from, set at build time
// via -ldflags "-X main.sourceSHA=<sha>" (packaging/release.sh). Empty in
// every other build.
var sourceSHA string

// ddsonicApp is buildApp as ddsonic ships it.
func ddsonicApp() *cli.Command {
	app := buildApp()
	app.Usage = "music for your terminal" // the logo's tagline, in place of cliamp's
	// A plain go build has no version; urfave hides --version when it's empty.
	if app.Version == "" {
		app.Version = "dev"
	}
	// A release build says which commit it was built from, so that the
	// binary alone identifies its source: "ddsonic version v1.0.0 (commit
	// <40 hex digits>)". Release acceptance compares it with the archive's
	// manifest and the expected release commit.
	if sourceSHA != "" {
		app.Version += " (commit " + sourceSHA + ")"
	}
	app.Commands = slices.DeleteFunc(app.Commands, func(c *cli.Command) bool {
		return slices.Contains(removedCommands, c.Name)
	})
	app.Flags = slices.DeleteFunc(app.Flags, func(f cli.Flag) bool {
		return slices.Contains(removedFlags, f.Names()[0])
	})
	for _, f := range app.Flags {
		if b, ok := f.(*cli.BoolWithInverseFlag); ok && b.Name == "help-bar" {
			b.Usage = "show the key bar at the bottom of the screen"
		}
		if s, ok := f.(*cli.StringFlag); ok && s.Name == "provider" {
			s.Usage = "default provider: " + strings.Join(startProviders, ", ") + " (cliamp is the legacy provider key for Internet Radio)"
			s.Validator = validProvider // providers_ddsonic.go
		}
	}
	// "--sound NAME" starts with a sound from Sounds; "--sound list" names
	// them (sounds_ddsonic.go, #274).
	app.Flags = append(app.Flags, soundFlag())
	app.Action = withSoundList(app.Action)
	if c := app.Command("setup"); c != nil {
		c.Usage = "set up Spotify and your Local music folder"
		c.Description = "Writes ~/.config/" + appdir.Name + "/config.toml, keeping what else is in it."
	}
	// "remote call save" says Track Save was retired before it dials, so a
	// player that is not running cannot hide that behind a socket error, and
	// nothing is sent to one that is.
	if r := app.Command("remote"); r != nil {
		if call := r.Command("call"); call != nil && call.Action != nil {
			action := call.Action
			call.Action = func(ctx context.Context, c *cli.Command) error {
				if strings.TrimSpace(c.Args().First()) == "save" {
					return fmt.Errorf("save: %w", errTrackSaveRetired)
				}
				return action(ctx, c)
			}
		}
		r.Commands = append(r.Commands, remoteSoundCommand()) // ddsonic: #274 (sounds_ddsonic.go)
	}
	// "playlist play NAME" plays a saved playlist in the running player, in
	// place of "load" (cli_paths_ddsonic.go, #274).
	if pl := app.Command("playlist"); pl != nil {
		pl.Commands = append(pl.Commands, playlistPlayCommand())
	}
	// history's options are for listing; "history clear" takes none.
	if h := app.Command("history"); h != nil {
		for _, f := range h.Flags {
			switch f := f.(type) {
			case *cli.IntFlag:
				f.Local = true
			case *cli.BoolFlag:
				f.Local = true
			}
		}
	}
	return app
}

// cliError is err as ddsonic prints it: upstream's usage messages name its own
// binary ("usage: cliamp volume <dB>").
func cliError(err error) string {
	return strings.Replace(err.Error(), "usage: cliamp ", "usage: "+appmeta.ClientName()+" ", 1)
}

// checkModeName rejects a shuffle or repeat value the player wouldn't accept,
// before it goes over IPC.
func checkModeName(op, name string) error {
	if ipc.ValidModeName(op, name) {
		return nil
	}
	return fmt.Errorf("%s must be %s (got %q)", op, strings.Join(ipc.ModeNames(op), ", "), name)
}
