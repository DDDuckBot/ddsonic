package main

// ddsonic (#274, Omakase III): the top-level help lists the commands in the
// approved groups, in this order, each alphabetized, and the startup options
// alphabetized with help and version last.

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// helpSections splits help text into its sections: a line ending in ":"
// starts one, and each command or option line under it is a name.
func helpSections(help string) (order []string, names map[string][]string) {
	names = map[string][]string{}
	section := ""
	head := regexp.MustCompile(`^ {0,3}(\S.*):$`)
	item := regexp.MustCompile(`^\s+(--?[\w-]+|[\w-]+)`)
	for _, line := range strings.Split(help, "\n") {
		line = strings.Replace(line, "--[no-]", "--", 1)
		if m := head.FindStringSubmatch(line); m != nil {
			section = m[1]
			order = append(order, section)
			continue
		}
		if m := item.FindStringSubmatch(line); m != nil && section != "" {
			names[section] = append(names[section], strings.TrimLeft(m[1], "-"))
		}
	}
	return order, names
}

func TestHelpGroupsCommands(t *testing.T) {
	soundsConfigDir(t)
	out, err := runSoundsCLI(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	order, names := helpSections(out)
	groups := []struct {
		name     string
		commands []string
	}{
		{"Playback Commands", []string{"next", "pause", "play", "prev", "queue", "seek", "stop", "toggle"}},
		{"Listening Preferences", []string{"device", "eq", "repeat", "shuffle", "sleep", "sound", "speed", "volume"}},
		{"Library Commands", []string{"history", "playlist"}},
		{"Application Commands", []string{"help", "remote", "setup", "spotify", "status", "theme", "update-check", "vis"}},
	}
	var want []string
	for _, g := range groups {
		want = append(want, g.name)
		if got := names[g.name]; !slices.Equal(got, g.commands) {
			t.Errorf("%s lists %q, want %q", g.name, got, g.commands)
		}
	}
	var got []string
	for _, s := range order {
		if strings.HasSuffix(s, "Commands") || s == "Listening Preferences" || s == "COMMANDS" {
			got = append(got, s)
		}
	}
	if !slices.Equal(got, append([]string{"COMMANDS"}, want...)) {
		t.Errorf("command sections %q, want COMMANDS then %q\n%s", got, want, out)
	}
	if len(names["COMMANDS"]) != 0 {
		t.Errorf("commands outside the groups: %q", names["COMMANDS"])
	}
}

func TestHelpAlphabetizesStartupOptions(t *testing.T) {
	soundsConfigDir(t)
	out, err := runSoundsCLI(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	_, names := helpSections(out)
	opts := names["GLOBAL OPTIONS"]
	if len(opts) < 3 {
		t.Fatalf("options %q\n%s", opts, out)
	}
	n := len(opts)
	if opts[n-2] != "help" || opts[n-1] != "version" {
		t.Errorf("options end %q, want help then version", opts[n-2:])
	}
	if !slices.IsSorted(opts[:n-2]) {
		t.Errorf("options are not alphabetized: %q", opts[:n-2])
	}
}

// ddsonic (#318, Frozen Duck): every command's usage in the help is lower
// case, urfave's own help command included, and history's description names
// where the TUI keeps the history (#324).
func TestHelpUsagesAndHistoryPlace(t *testing.T) {
	soundsConfigDir(t)
	out, err := runSoundsCLI(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	usage := regexp.MustCompile(`(?m)^ {5}[\w-]+(?:, \w+)?\s{2,}(\S)`)
	for _, m := range usage.FindAllStringSubmatch(out, -1) {
		if strings.ToLower(m[1]) != m[1] {
			t.Errorf("usage starts upper case: %q", strings.TrimSpace(m[0]))
		}
	}
	if !strings.Contains(out, "help, h       show a list of commands or help for one command") {
		t.Errorf("help's own usage is not lower case:\n%s", out)
	}
	out, err = runSoundsCLI(t, "history", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "under Local → Recently Played.") || strings.Contains(out, "Local Playlists") {
		t.Errorf("history --help does not name Local → Recently Played:\n%s", out)
	}
}
