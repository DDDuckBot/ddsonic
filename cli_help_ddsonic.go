package main

// ddsonic (#274, Omakase III): the top-level help in the approved groups.
// Each command has its group; the help lists the groups in the order below
// (urfave would sort them by name) and each group's commands, and the
// startup options, alphabetized, with help and version last. urfave's own
// help command has no group of its own: it is listed first under
// Application Commands, where it falls alphabetically.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"
)

const applicationGroup = "Application Commands"

// helpGroups are the groups, in the order the help lists them, and their
// commands. history is not in the approved lists; it is under Library
// until the owner decides where it goes or that it retires.
var helpGroups = []struct {
	name     string
	commands []string
}{
	{"Playback Commands", []string{"next", "pause", "play", "prev", "queue", "seek", "stop", "toggle"}},
	{"Listening Preferences", []string{"device", "eq", "repeat", "shuffle", "sleep", "sound", "speed", "volume"}},
	{"Library Commands", []string{"history", "playlist"}},
	{applicationGroup, []string{"remote", "setup", "spotify", "status", "theme", "update-check", "vis"}},
}

// groupHelp groups app's commands, sorts them and its options, and lists
// the groups in helpGroups' order.
func groupHelp(app *cli.Command) {
	// urfave's help command is the only usage it writes; it is capitalized
	// where every other command's usage is not (#318).
	cli.UsageCommandHelp = "show a list of commands or help for one command"
	for _, c := range app.Commands {
		for _, g := range helpGroups {
			if slices.Contains(g.commands, c.Name) {
				c.Category = g.name
			}
		}
	}
	slices.SortStableFunc(app.Commands, func(a, b *cli.Command) int { return strings.Compare(a.Name, b.Name) })
	slices.SortStableFunc(app.Flags, func(a, b cli.Flag) int { return strings.Compare(a.Names()[0], b.Names()[0]) })
	app.CustomRootCommandHelpTemplate = strings.Replace(cli.RootCommandHelpTemplate,
		`{{template "visibleCommandCategoryTemplate" .}}`, groupedCommandsTemplate(), 1)
}

// groupedCommandsTemplate is urfave's category listing, one group at a
// time in helpGroups' order; the commands without a group (help) open
// Application Commands.
func groupedCommandsTemplate() string {
	const commands = `{{range .VisibleCommands}}
     {{join .Names ", "}}{{"\t"}}{{.Usage}}{{end}}`
	var b strings.Builder
	for _, g := range helpGroups {
		ungrouped := ""
		if g.name == applicationGroup {
			ungrouped = `{{range $.VisibleCategories}}{{if not .Name}}` + commands + `{{end}}{{end}}`
		}
		fmt.Fprintf(&b, `{{range .VisibleCategories}}{{if eq .Name %q}}

   {{.Name}}:%s%s{{end}}{{end}}`, g.name, ungrouped, commands)
	}
	return b.String()
}
