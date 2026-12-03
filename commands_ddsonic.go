package main

// ddsonic: subcommands of its own. Kept out of commands.go so upstream
// merges there stay conflict-free; commands.go registers them with one
// tagged line.

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/internal/ytretired"
)

// youtubeCommand is "ddsonic youtube", which signed in to YouTube Music
// until ddsonic retired YouTube. It stays as a hidden command that says so,
// whatever follows it ("youtube signin --force"): otherwise the word would
// fall through to the player as a file to open.
func youtubeCommand() *cli.Command {
	return &cli.Command{
		Name:            "youtube",
		Hidden:          true,
		SkipFlagParsing: true,
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("%w: there is nothing to sign in to (see docs/ddsonic/youtube.md)", ytretired.ErrRetired)
		},
	}
}
