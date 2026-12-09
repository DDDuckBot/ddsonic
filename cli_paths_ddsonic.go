package main

// ddsonic (#274, Omakase III): how the words on the command line are read.
// A word that names a command runs it, even beside a file or folder of that
// name; "./NAME" names the file, and so does every word after a "--" that
// comes before the first word. A start whose arguments hold nothing to play
// says why, in place of opening an empty player. "playlist play NAME" plays
// a saved playlist in the running player, in place of "load".

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/external/local"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/resolve"
)

// completionFlag is the word a shell's completion script appends.
const completionFlag = "--generate-shell-completion"

// runCLI runs the shipped command line, args with the program name first.
func runCLI(ctx context.Context, args []string) error {
	if ok, err := cobolGenerator(args); ok { // cli_cobol_ddsonic.go
		return err
	}
	app := ddsonicApp()
	if len(args) > 1 && explicitPaths(app, args[1:]) {
		// The words are paths: no word after "--" is looked up as a command.
		app.SuggestCommandFunc = func([]*cli.Command, string) string { return "" }
	}
	return app.Run(ctx, args)
}

// explicitPaths reports whether args, the command line after the program
// name, has a "--" before its first word, so that urfave would otherwise
// still look that word up as a command. It reads the root's options as
// urfave does: an option that takes a value takes the next argument unless
// it is written --name=value, and "-" followed by a non-letter ("-5") is a
// word. A shell completion request is left alone.
func explicitPaths(app *cli.Command, args []string) bool {
	if len(args) > 0 && args[len(args)-1] == completionFlag {
		return false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return true
		case strings.TrimSpace(a) == "", a[0] != '-', a == "-":
			return false
		}
		r, _ := utf8.DecodeRuneInString(a[1:])
		if r != '-' && !unicode.IsLetter(r) {
			return false
		}
		name, _, inline := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !inline && takesValue(app, name) {
			i++
		}
	}
	return false
}

// takesValue reports whether the root option name takes a value.
func takesValue(app *cli.Command, name string) bool {
	for _, f := range app.Flags {
		for _, n := range f.Names() {
			if n == name {
				v, ok := f.(interface{ TakesValue() bool })
				return ok && v.TakesValue()
			}
		}
	}
	return false
}

// nothingToPlay is nil when the start has something to play: queued
// tracks in its start queue (the arguments' own, and those of --playlist,
// beside which arguments that give nothing are skipped) or URLs still to
// fetch, or when there were no arguments.
// Otherwise it says, for each argument, why it gave nothing: an argument
// that is missing never gets here (resolve.Args refuses it), and a URL
// always gives a stream or a list to fetch.
func nothingToPlay(args []string, r resolve.Result, queued int) error {
	if len(args) == 0 || queued > 0 || len(r.Pending) > 0 {
		return nil
	}
	var why []string
	for _, a := range args {
		info, err := os.Stat(a)
		switch {
		case err != nil:
			why = append(why, fmt.Sprintf("%q matches no audio file", a))
		case info.IsDir():
			why = append(why, fmt.Sprintf("folder %q has no audio files", a))
		case playlist.IsLocalM3U(a) || playlist.IsLocalPLS(a):
			why = append(why, fmt.Sprintf("playlist file %q has no tracks", a))
		default:
			why = append(why, fmt.Sprintf("%q is not an audio file or playlist", a))
		}
	}
	return errors.New("nothing to play: " + strings.Join(why, "; "))
}

// playlistPlayCommand is "playlist play NAME": the running player's queue
// becomes the saved playlist NAME, which plays. It is the IPC load
// operation, which "load" sent before it was replaced (#274).
func playlistPlayCommand() *cli.Command {
	return &cli.Command{
		Name:      "play",
		Usage:     "play a playlist in the running player, in place of its queue",
		ArgsUsage: "\"Name\"",
		Action: func(ctx context.Context, c *cli.Command) error {
			name := c.Args().First()
			if c.Args().Len() != 1 || strings.TrimSpace(name) == "" {
				return fmt.Errorf("usage: %s playlist play \"Name\"", appmeta.ClientName())
			}
			// The player reads the same playlists directory, so a name it
			// would not find is refused here, with a message, before any send.
			if prov := local.New(); prov == nil || !prov.Exists(name) {
				return fmt.Errorf("playlist %q not found (%s playlist list shows them)", name, appmeta.ClientName())
			}
			resp, err := ipcSendWithContext(ctx, "load", ipc.Request{Playlist: name})
			if err != nil {
				return err
			}
			tracks := "tracks"
			if resp.Total == 1 {
				tracks = "track"
			}
			_, err = fmt.Fprintf(c.Root().Writer, "Playing playlist %q (%d %s)\n", name, resp.Total, tracks)
			return err
		},
	}
}
