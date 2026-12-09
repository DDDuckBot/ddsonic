package main

// ddsonic: the hidden stubs of retired commands are gone (#274). Each word
// now reaches the player as any other word does, as a FILE argument, so a
// file or folder with that name plays, and a missing one gets the ordinary
// path diagnostic. Every expectation here is the behavior of a word that was
// never a command ("nosuchword"), so the retired words keep no behavior of
// their own.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/config"
)

// retiredWordStarts are command lines of the retired stubs, each with what
// followed it when it was a command. The word comes first or after flags.
var retiredWordStarts = [][]string{
	{"mono"},
	{"mono", "on"},
	{"open", "cliamp://play?url=https%3A%2F%2Fexample.invalid%2Fa.mp3"},
	{"plugins"},
	{"plugins", "list"},
	{"protocol", "register"},
	{"radio"},
	{"--volume", "2", "radio"},
	{"qobuz", "reset"},
	{"tidal", "probe", "query"},
	{"youtube"},
	{"youtube", "signin", "--force"},
	{"upgrade"},
	{"upgrade", "--prerelease"},
	// visstream was a full command, retired with the EQ-band controls
	// (#274/#302); its word goes the same way.
	{"visstream"},
	{"visstream", "--fps", "10"},
	// load, which loaded a playlist into the running player, was replaced
	// by "playlist play" with no alias (Omakase III); its word goes the
	// same way.
	{"load", "Lofi"},
}

// retiredWord is the index of the retired word in args: the first argument
// that is neither a flag nor --volume's value.
func retiredWord(args []string) int {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") && (i == 0 || args[i-1] != "--volume") {
			return i
		}
	}
	panic("no word in " + strings.Join(args, " "))
}

// asUnknownWord is args with its retired word replaced by one that was never
// a command.
func asUnknownWord(args []string) []string {
	out := slices.Clone(args)
	out[retiredWord(args)] = "nosuchword"
	return out
}

// retiredRefusal reports whether msg is one of the stubs' old answers.
func retiredRefusal(msg string) bool {
	for _, s := range []string{"not part of", "retired", "update itself"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// A retired word goes where an unknown word goes. The malformed config.toml
// makes a start that reaches the player stop with config.SyntaxError, so no
// TUI opens; a flag the root does not know stops it earlier, with the same
// error for both.
func TestRetiredCommandWordsRouteLikeAnyWord(t *testing.T) {
	dir := shortConfigDir(t)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("this is not toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args []string) error {
		return ddsonicApp().Run(context.Background(), append([]string{"ddsonic"}, args...))
	}
	for _, args := range retiredWordStarts {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			want := run(asUnknownWord(args))
			got := run(args)
			if got == nil || want == nil {
				t.Fatalf("got %v, unknown word %v: want both to fail", got, want)
			}
			if retiredRefusal(got.Error()) {
				t.Fatalf("%q still answers as a retired stub: %v", args, got)
			}
			var gotSyntax, wantSyntax *config.SyntaxError
			if errors.As(want, &wantSyntax) {
				if !errors.As(got, &gotSyntax) {
					t.Errorf("%q = %v; the unknown word reached the player (%v)", args, got, want)
				}
				return
			}
			if got.Error() != want.Error() {
				t.Errorf("%q = %v, the unknown word = %v", args, got, want)
			}
		})
	}
}

// The executable answers a retired word with the ordinary path diagnostic and
// status, run offline from an empty directory with no config.toml.
func TestBinaryRetiredCommandWordIsAPath(t *testing.T) {
	bin := builtDdsonic(t)
	configDir := shortConfigDir(t)
	for _, args := range retiredWordStarts {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--") && a != "--volume" }) {
				t.Skip("an unknown flag stops the start first; routing covers it")
			}
			_, wantErr, wantExit := runDdsonicIn(t, bin, configDir, t.TempDir(), asUnknownWord(args)...)
			_, gotErr, gotExit := runDdsonicIn(t, bin, configDir, t.TempDir(), args...)
			if retiredRefusal(gotErr) {
				t.Fatalf("%q still answers as a retired stub: %s", args, gotErr)
			}
			word := args[retiredWord(args)]
			if gotExit != wantExit || gotExit == 0 {
				t.Errorf("%q exit %d, the unknown word exit %d (%s)", args, gotExit, wantExit, wantErr)
			}
			if want := strings.ReplaceAll(wantErr, "nosuchword", word); gotErr != want {
				t.Errorf("%q stderr:\n%s\nwant, as for an unknown word:\n%s", args, gotErr, want)
			}
			if !strings.Contains(gotErr, `stat audio path "`+word+`"`) {
				t.Errorf("%q does not get the path diagnostic: %s", args, gotErr)
			}
		})
	}
}

// runDdsonicIn is runDdsonic from the working directory dir, which holds
// no file of the word's name.
func runDdsonicIn(t *testing.T, bin, configDir, dir string, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	t.Chdir(dir)
	return runDdsonic(t, bin, configDir, args...)
}
