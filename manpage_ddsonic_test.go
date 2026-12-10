package main

// ddsonic (#316, Omakase V §19): the manual page, packaging/linux/ddsonic.1,
// is written by hand. These tests hold it to the command line ddsonicApp
// builds, both ways, so that the page can neither miss a command or option
// nor keep one the command line no longer has.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

const manPagePath = "packaging/linux/ddsonic.1"

// manPage is the page split into its sections (.SH), each section's text
// with the roff escapes taken out, and the tags of its .TP entries.
type manPage struct {
	text map[string]string
	tags map[string][]string
}

var (
	manFont   = regexp.MustCompile(`\\f(\[[A-Z]*\]|[BIRP])`)
	manQuotes = regexp.MustCompile(`"([^"]*)"`)
)

// manPlain is roff source as a reader sees it, near enough to compare names.
func manPlain(s string) string {
	s = manFont.ReplaceAllString(s, "")
	s = strings.NewReplacer(`\-`, "-", `\(em`, "—", `\(en`, "–", `\(aq`, "'", `\e`, `\`, `\&`, "", `\ `, " ").Replace(s)
	return s
}

// manTagLine is a .TP tag line as the reader sees it: ".BR \-\-a ", " \-\-b"
// reads "--a, --b".
func manTagLine(line string) string {
	if strings.HasPrefix(line, ".") {
		_, rest, _ := strings.Cut(line, " ")
		line = manQuotes.ReplaceAllString(rest, "$1")
		line = strings.Join(strings.Fields(line), " ")
		line = strings.ReplaceAll(line, " , ", ", ")
	}
	return strings.TrimSpace(manPlain(line))
}

func readManPage(t *testing.T) manPage {
	t.Helper()
	src, err := os.ReadFile(manPagePath)
	if err != nil {
		t.Fatalf("the manual page: %v", err)
	}
	page := manPage{text: map[string]string{}, tags: map[string][]string{}}
	section := ""
	lines := strings.Split(string(src), "\n")
	for i, line := range lines {
		if name, ok := strings.CutPrefix(line, ".SH "); ok {
			section = strings.Trim(name, `"`)
			continue
		}
		if line == ".TP" && i+1 < len(lines) {
			page.tags[section] = append(page.tags[section], manTagLine(lines[i+1]))
		}
		page.text[section] += manPlain(line) + "\n"
	}
	return page
}

// cliCommands is every visible command path below root, "playlist create"
// and the rest, without urfave's help.
func cliCommands(root *cli.Command) map[string]*cli.Command {
	out := map[string]*cli.Command{}
	var walk func(prefix string, c *cli.Command)
	walk = func(prefix string, c *cli.Command) {
		for _, sub := range c.VisibleCommands() {
			if sub.Name == "help" {
				continue
			}
			path := strings.TrimSpace(prefix + " " + sub.Name)
			out[path] = sub
			walk(path, sub)
		}
	}
	walk("", root)
	return out
}

// flagSpellings is every way to write f: its names and aliases, and a
// --[no-] option's --no- form.
func flagSpellings(f cli.Flag) []string {
	var out []string
	for _, n := range f.Names() {
		if len(n) == 1 {
			out = append(out, "-"+n)
		} else {
			out = append(out, "--"+n)
		}
	}
	if b, ok := f.(*cli.BoolWithInverseFlag); ok {
		out = append(out, "--no-"+b.Name)
	}
	return out
}

// manOption is an option written on the page: a letter after the dashes,
// so that -50 and -10 are numbers.
var manOption = regexp.MustCompile(`(?:^|[\s,\[(])(--?[a-z][a-z0-9-]*)`)

// TestManPageListsTheCommandLine: every command, startup option and command
// option the binary offers is on the page, and the page offers nothing
// else.
func TestManPageListsTheCommandLine(t *testing.T) {
	page := readManPage(t)
	app := ddsonicApp()

	// Startup options: the OPTIONS entries name exactly the root's flags.
	var want []string
	for _, f := range app.VisibleFlags() {
		want = append(want, flagSpellings(f)...)
	}
	// urfave adds --help and --version (ddsonicApp always has a version)
	// when the command runs, not before.
	want = append(want, flagSpellings(cli.HelpFlag)...)
	want = append(want, flagSpellings(cli.VersionFlag)...)
	var got []string
	for _, tag := range page.tags["OPTIONS"] {
		for _, m := range manOption.FindAllStringSubmatch(tag, -1) {
			got = append(got, m[1])
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	got = slices.Compact(got)
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("OPTIONS has no entry for %s", w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			t.Errorf("OPTIONS has an entry for %s, which ddsonic does not take", g)
		}
	}

	// Commands: each has an entry whose tag starts with its path, and each
	// entry's tag starts with a command's path.
	commands := cliCommands(app)
	tags := page.tags["COMMANDS"]
	starts := func(tag, path string) bool {
		return tag == path || strings.HasPrefix(tag, path+" ")
	}
	for path := range commands {
		if !slices.ContainsFunc(tags, func(tag string) bool { return starts(tag, path) }) {
			t.Errorf("COMMANDS has no entry for %q", path)
		}
	}
	for _, tag := range tags {
		named := false
		for path := range commands {
			named = named || starts(tag, path)
		}
		if !named {
			t.Errorf("COMMANDS has an entry %q, which names no command of ddsonic", tag)
		}
	}

	// A command's own options are in COMMANDS, and every option written
	// there is one some command takes.
	var taken []string
	for path, c := range commands {
		for _, f := range c.VisibleFlags() {
			if slices.Contains(f.Names(), "help") {
				continue
			}
			for _, s := range flagSpellings(f) {
				taken = append(taken, s)
				if !regexp.MustCompile(`(^|[^a-z0-9-])` + regexp.QuoteMeta(s) + `([^a-z0-9-]|$)`).MatchString(page.text["COMMANDS"]) {
					t.Errorf("COMMANDS does not name %s %s", path, s)
				}
			}
		}
	}
	for _, m := range manOption.FindAllStringSubmatch(page.text["COMMANDS"], -1) {
		if !slices.Contains(taken, m[1]) && !slices.Contains(want, m[1]) {
			t.Errorf("COMMANDS names %s, which no command takes", m[1])
		}
	}
}

// TestManPageStatesTheSettledGrammar: the values the command line enforces
// are the ones the page gives (#274's fixed volume range, the speed and
// sleep limits), and the theme words the player resolves.
func TestManPageStatesTheSettledGrammar(t *testing.T) {
	page := readManPage(t)
	all := strings.Join([]string{page.text["OPTIONS"], page.text["COMMANDS"]}, "\n")
	all = strings.Join(strings.Fields(all), " ")
	for _, want := range []string{
		volumeRange, // −50 to +6, from the player's limits
		"0.25 to 2",
		"1 to 1440",
		"theme default",
		"update-check",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if got := strings.Count(all, "to +6"); got < 2 {
		t.Errorf("the volume range is given %d times; want it for --volume and for volume", got)
	}
	// Homeward §8: muted, volume shows the level unmuting returns to, a set
	// level unmutes at itself, and the volume is the player's, not the mixer's.
	for _, want := range []string{
		"While muted, it shows the level unmuting returns to, and setting a level unmutes at that level.",
		"it never changes the system mixer's.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the volume entry does not say %q", want)
		}
	}
	for _, old := range []string{"-30", "volume_min", "Changing the volume while muted unmutes"} {
		if strings.Contains(all, old) {
			t.Errorf("the page still says %q", old)
		}
	}
}

// TestManPageRendersCleanly formats the page with groff's man macros and
// every warning on, as man(1) would format it.
func TestManPageRendersCleanly(t *testing.T) {
	groff, err := exec.LookPath("groff")
	if err != nil {
		t.Skip("groff is not installed")
	}
	cmd := exec.Command(groff, "-man", "-ww", "-z", "-t", manPagePath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil || stderr.Len() > 0 {
		t.Errorf("groff: %v\n%s", err, stderr.String())
	}
	header, err := os.ReadFile(manPagePath)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\.TH DDSONIC 1 `).Match(header) {
		t.Error("the page's .TH does not name DDSONIC in section 1")
	}
}

// TestManPageInstallsWithTheShareTree runs packaging/desktop.sh, which lays
// out share/ for the release archive (packaging/release.sh) and for `make
// install`, and the AUR recipe's package() on an archive laid out that way:
// both put the page where man(1) looks for it. The share tree and the AUR
// package are Linux packaging, and both use GNU install's -D; the macOS
// archive carries neither (packaging/darwin-arm64).
func TestManPageInstallsWithTheShareTree(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the share tree and the AUR package are Linux packaging")
	}

	want, err := os.ReadFile(manPagePath)
	if err != nil {
		t.Fatal(err)
	}

	archive := filepath.Join(t.TempDir(), "ddsonic-1.0.0-linux-amd64")
	if out, err := exec.Command("sh", "packaging/desktop.sh", filepath.Join(archive, "share")).CombinedOutput(); err != nil {
		t.Fatalf("desktop.sh: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(archive, "share", "man", "man1", "ddsonic.1")); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the share tree has no copy of %s at man/man1/ddsonic.1 (%v)", manPagePath, err)
	}

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash to read the AUR recipe")
	}
	// The archive's other files, as release.sh puts them, so that the
	// recipe's other lines have what they install.
	for _, name := range []string{"ddsonic", "LICENSE", "LICENSE-GPL-3.0", "THIRD_PARTY_NOTICES", "README.md", "CHANGELOG.md"} {
		if err := os.WriteFile(filepath.Join(archive, name), []byte("synthetic\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"assets", "docs"} {
		if err := os.MkdirAll(filepath.Join(archive, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	recipe, err := filepath.Abs("packaging/aur/PKGBUILD")
	if err != nil {
		t.Fatal(err)
	}
	pkgdir := t.TempDir()
	cmd := exec.Command(bash, "-euc", `source "$1"; cd "$2"; package`, "bash", recipe, filepath.Dir(archive))
	cmd.Env = append(os.Environ(), "pkgdir="+pkgdir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PKGBUILD package(): %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(pkgdir, "usr", "share", "man", "man1", "ddsonic.1")); err != nil || !bytes.Equal(got, want) {
		t.Errorf("the package has no copy of %s at /usr/share/man/man1/ddsonic.1 (%v)", manPagePath, err)
	}
}
