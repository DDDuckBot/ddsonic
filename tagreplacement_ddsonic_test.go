package main

// The tracked dhowden/tag replacement (third_party/dhowden-tag) and its
// binding (docs/ddsonic/upstream.md). The provenance records the upstream
// base's Go module checksum, each patch with its SHA-256, and the tracked
// tree's hash. Here the tracked tree must hash to that record, and with its
// patches reversed it must hash to the upstream base, so the tree the build
// uses is the base plus exactly the recorded patches. It needs only git and
// the repository: no module cache and no network.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	tagModule     = "github.com/dhowden/tag"
	tagPin        = "v0.0.0-20240417053706-3d75831295e8"
	tagTree       = "third_party/dhowden-tag"
	tagProvenance = "third_party/dhowden-tag.provenance"
	tagPatches    = "patches/dhowden-tag"
)

type tagProv struct {
	values  map[string]string
	patches [][2]string // path, sha256 hex, in the order they apply
}

func readTagProvenance(t *testing.T) tagProv {
	t.Helper()
	data, err := os.ReadFile(tagProvenance)
	if err != nil {
		t.Fatal(err)
	}
	p := tagProv{values: map[string]string{}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		switch {
		case f[0] == "patch" && len(f) == 3 && strings.HasPrefix(f[2], "sha256:"):
			p.patches = append(p.patches, [2]string{f[1], strings.TrimPrefix(f[2], "sha256:")})
		case len(f) != 2 || f[0] == "patch":
			t.Fatalf("%s: malformed line %q", tagProvenance, line)
		case p.values[f[0]] != "":
			t.Fatalf("%s: %s appears twice", tagProvenance, f[0])
		default:
			p.values[f[0]] = f[1]
		}
	}
	for _, k := range []string{"module", "base-version", "base-h1", "base-gomod-h1", "active-h1"} {
		if p.values[k] == "" {
			t.Fatalf("%s lacks %s", tagProvenance, k)
		}
	}
	if len(p.values) != 5 {
		t.Fatalf("%s has keys beyond the five expected: %v", tagProvenance, p.values)
	}
	if p.values["module"] != tagModule || p.values["base-version"] != tagPin {
		t.Fatalf("%s names %s@%s, want %s@%s", tagProvenance, p.values["module"], p.values["base-version"], tagModule, tagPin)
	}
	if len(p.patches) == 0 {
		t.Fatalf("%s records no patch", tagProvenance)
	}
	return p
}

// moduleHash1 is the dirhash Go records in go.sum (x/mod's dirhash.Hash1),
// as the go-librespot contract gate computes it.
func moduleHash1(t *testing.T, root string) string {
	t.Helper()
	prefix := tagModule + "@" + tagPin
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	h := sha256.New()
	for _, rel := range files {
		if strings.Contains(rel, "\n") {
			t.Fatal(errors.New("a file name contains a newline"))
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(h, "%x  %s/%s\n", sha256.Sum256(data), prefix, rel)
	}
	return "h1:" + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func copyTagTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTagReplacementIsTheBaseWithTheRecordedPatches(t *testing.T) {
	p := readTagProvenance(t)

	goMod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("replace %s %s => ./%s\n", tagModule, tagPin, tagTree); bytes.Count(goMod, []byte(want)) != 1 {
		t.Fatalf("go.mod does not hold exactly one %q", strings.TrimSpace(want))
	}

	// Every patch is in the tree at its recorded hash, and nothing else is.
	var listed, present []string
	for _, patch := range p.patches {
		listed = append(listed, patch[0])
		data, err := os.ReadFile(filepath.FromSlash(patch[0]))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != patch[1] {
			t.Fatalf("%s hashes to %x, the provenance records %s", patch[0], sum, patch[1])
		}
	}
	entries, err := os.ReadDir(tagPatches)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		present = append(present, tagPatches+"/"+e.Name())
	}
	slices.Sort(listed)
	if !slices.Equal(listed, present) {
		t.Fatalf("%s holds %v; the provenance records %v", tagPatches, present, listed)
	}

	if got := moduleHash1(t, tagTree); got != p.values["active-h1"] {
		t.Fatalf("the tracked tree hashes to %s, the provenance records active-h1 %s", got, p.values["active-h1"])
	}

	// With the patches reversed, in reverse order, the tracked tree is the
	// upstream module Go authenticated: its go.sum hash.
	reversed := filepath.Join(t.TempDir(), "tag")
	copyTagTree(t, tagTree, reversed)
	for i := len(p.patches) - 1; i >= 0; i-- {
		patch, err := filepath.Abs(filepath.FromSlash(p.patches[i][0]))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", "apply", "-R", "--whitespace=nowarn", patch)
		cmd.Dir = reversed
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(reversed))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("reverse %s: %v\n%s", p.patches[i][0], err, out)
		}
	}
	if got := moduleHash1(t, reversed); got != p.values["base-h1"] {
		t.Fatalf("the tracked tree with its patches reversed hashes to %s, the upstream base-h1 is %s", got, p.values["base-h1"])
	}
}
