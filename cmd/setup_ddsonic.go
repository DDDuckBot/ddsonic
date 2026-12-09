package cmd

// ddsonic: setup as ddsonic 1.0 ships it (docs/ddsonic/cli-audit.md). Upstream's
// wizard and its provider list stay whole, so its tests and merges keep
// working; ddsonic offers only what it uses: Spotify and the Local music
// folder. A rerun keeps the keys of a section the wizard doesn't
// manage (owner, 2026-10-02), and every write replaces config.toml
// atomically. setup.go calls in through tagged lines.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/local"
)

// newDdsonicSetupModel is upstream's wizard with ddsonic's two entries.
func newDdsonicSetupModel() *setupModel {
	m := newSetupModel()
	m.provs = ddsonicSetupProviders()
	return m
}

// ddsonicSetupProviders lists what ddsonic sets up, Spotify reworded from
// upstream's spec.
func ddsonicSetupProviders() []providerSpec {
	var spotify providerSpec
	for _, p := range providers() {
		if p.key == "spotify" {
			spotify = p
		}
	}

	spotify.intro = []string{
		"Your Spotify library: albums, artists, playlists and liked songs.",
		"Requires a Spotify Premium account.",
		"",
		"Recommended: your own Spotify Developer app, from",
		"developer.spotify.com/dashboard, with the redirect URI",
		"http://127.0.0.1:19872/login. Its client_id gives ddsonic a quota",
		"of its own for syncing your library and searching.",
		"",
		"Otherwise ddsonic uses the built-in client_id shared by every",
		"librespot-based player, which Spotify rate-limits more often.",
		"",
		"You sign in from ddsonic's library: open Spotify there and",
		"press Enter on \"Sign in to Spotify\".",
	}
	spotify.save = mergeSave(spotify)

	return []providerSpec{spotify, localSetupSpec()}
}

// localSetupSpec sets the folder Local's Albums, Artists and Genres are
// indexed from: initial_directory, a top-level key. The folder is checked
// in the background, like a server, but a failed check is final: only a
// readable folder is saved.
func localSetupSpec() providerSpec {
	current := currentMusicDir()
	return providerSpec{
		key:  "local",
		name: "Local music folder",
		intro: []string{
			"The folder ddsonic indexes for Local's albums, artists and genres.",
			"",
			"Now: " + current,
		},
		fields: []fieldSpec{
			{key: "initial_directory", label: "Music folder", defaultV: current,
				help: "leave blank to keep " + current + "; ~ is your home folder"},
		},
		extraValidate: func(v map[string]string) error {
			_, err := folderPath(v["initial_directory"])
			return err
		},
		validate: func(v map[string]string) error {
			dir, err := folderPath(v["initial_directory"])
			if err != nil {
				return err
			}
			return readableFolder(dir)
		},
		strict: true,
		save: func(v map[string]string) (string, error) {
			dir, err := folderPath(v["initial_directory"])
			if err != nil {
				return "", err
			}
			if err := setTopLevelKey("initial_directory", config.QuoteString(dir)); err != nil {
				return "", err
			}
			return "Saved initial_directory = " + dir + ".", nil
		},
	}
}

// currentMusicDir is the folder ddsonic indexes now. A config.toml that
// doesn't load leaves the fallbacks.
func currentMusicDir() string {
	cfg, err := config.Load()
	if err != nil {
		return local.MusicDir("")
	}
	return local.MusicDir(cfg.InitialDirectory)
}

// folderPath is a typed folder made absolute, with ~ expanded, without
// touching the disk. The path is written as a quoted TOML string
// (config.QuoteString); a line break or a quote at the end is still refused,
// as before #75.
func folderPath(input string) (string, error) {
	dir := local.ExpandPath(strings.TrimSpace(input))
	if dir == "" {
		return "", errors.New("a music folder is required")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	// Checked on the path as written: Abs drops a trailing slash.
	if strings.ContainsAny(dir, "\r\n") || strings.HasSuffix(dir, `"`) || strings.HasSuffix(dir, "'") {
		return "", errors.New("config.toml can't hold that folder's name (a line break, or a quote at the end)")
	}
	return dir, nil
}

// readableFolder checks that dir is a folder ddsonic can list, reading one
// entry rather than the whole folder.
func readableFolder(dir string) error {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s does not exist", dir)
	case err != nil:
		return err
	case !info.IsDir():
		return fmt.Errorf("%s is not a folder", dir)
	}
	f, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("%s can't be read: %w", dir, err)
	}
	defer f.Close()
	if _, err := f.ReadDir(1); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s can't be read: %w", dir, err)
	}
	return nil
}

// mergeSave saves spec's section, managing only its own keys: the fields'
// and the body's. A managed key the body leaves out (client_id after
// switching to the shared one) is removed; every other line stays.
func mergeSave(spec providerSpec) func(map[string]string) (string, error) {
	return func(v map[string]string) (string, error) {
		body := spec.body(v)
		managed := map[string]bool{}
		for _, f := range spec.fields {
			managed[f.key] = true
		}
		for _, st := range config.Statements(strings.Split(body, "\n")) {
			if st.Key != "" {
				managed[st.Key] = true
			}
		}
		header, err := mergeSection(spec.section, body, managed)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Saved %s section.", header), nil
	}
}

// mergeSection writes body into the last [name] section (a new one when
// there is none), keeping the rest of the file. config.Load reads repeated
// sections in file order, so the last one decides; the others lose their
// managed keys too, and keep their other lines. It returns the header it
// wrote under.
func mergeSection(name, body string, managed map[string]bool) (string, error) {
	path, err := configFilePath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	unlock, err := config.LockConfig(path)
	if err != nil {
		return "", err
	}
	defer unlock()
	bodyLines := strings.Split(strings.TrimRight(body, "\n"), "\n")

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	var lines []string
	if len(data) > 0 {
		lines = strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}
	if err := config.RefuseInlineSection(path, lines, name); err != nil {
		return "", err
	}

	// ddsonic: statements, not lines, so that a managed key's value over
	// several lines goes whole (#75).
	stmts := config.Statements(lines)
	text := func(st config.Statement) []string { return lines[st.Start:st.End] }
	named := func(st config.Statement) bool {
		return st.Header && strings.EqualFold(st.Name, name)
	}
	last := -1 // the last matching header, where the body goes
	for i, st := range stmts {
		if named(st) {
			last = i
		}
	}

	var out []string
	header := ""
	for i := 0; i < len(stmts); {
		at, st := i, stmts[i]
		i++
		if !named(st) {
			out = append(out, text(st)...)
			continue
		}
		// A matching section: its statements up to the next header.
		end := i
		for end < len(stmts) && !stmts[end].Header {
			end++
		}
		section := stmts[i:end]
		i = end
		trail := len(section) // blank lines before the next section stay last
		for trail > 0 && isBlank(text(section[trail-1])) {
			trail--
		}
		out = append(out, text(st)...)
		for _, s := range section[:trail] {
			if s.Key == "" || !managed[s.Key] {
				out = append(out, text(s)...)
			}
		}
		if at == last {
			header = "[" + st.Name + "]"
			out = append(out, bodyLines...)
		}
		for _, s := range section[trail:] {
			out = append(out, text(s)...)
		}
	}
	if header == "" {
		header = "[" + name + "]"
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(append(out, header), bodyLines...)
	}
	return header, config.WriteSectionUpdate(path, data, []byte(strings.Join(out, "\n")+"\n"))
}

func isBlank(lines []string) bool {
	return !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) != "" })
}

// setTopLevelKey sets a key above the first section: in place when it is
// there, else after the last top-level line, so a blank line before the
// first section stays. A key the file holds as a table is not replaced, and
// an edit that would make a readable file unreadable is not written.
func setTopLevelKey(key, value string) error {
	path, err := configFilePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	unlock, err := config.LockConfig(path)
	if err != nil {
		return err
	}
	defer unlock()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := config.RefuseTableSetting(path, data, key); err != nil {
		return err
	}
	line := key + " = " + value
	var lines []string
	if len(data) > 0 {
		lines = strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}
	first := len(lines)
	at := 0 // after the last non-blank top-level statement
	for _, st := range config.Statements(lines) {
		if st.Header {
			first = st.Start
			break
		}
		if st.Key == key {
			return writeConfigUpdate(path, data, config.ReplaceStatement(lines, st, line))
		}
		if !isBlank(lines[st.Start:st.End]) {
			at = st.End
		}
	}
	insert := []string{line}
	if at == first && first < len(lines) {
		insert = append(insert, "") // directly above a section header
	}
	return writeConfigUpdate(path, data, slices.Insert(lines, at, insert...))
}

func writeConfigUpdate(path string, original []byte, lines []string) error {
	return config.WriteSectionUpdate(path, original, []byte(strings.Join(lines, "\n")+"\n"))
}

// persist saves the active spec: its own way when it has one (ddsonic's
// entries), else upstream's section rewrite.
func (m *setupModel) persist(spec providerSpec) (string, error) {
	if spec.save != nil {
		return spec.save(m.values)
	}
	if err := saveSection(spec.section, spec.body(m.values)); err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved [%s] section.", spec.section), nil
}
