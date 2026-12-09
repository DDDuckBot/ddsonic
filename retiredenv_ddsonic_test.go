// ddsonic: the hidden Navidrome and Lyrion servers are not reached through
// NAVIDROME_* or LYRION_* (#302).

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/lyrion"
	"github.com/bjarneo/cliamp/external/navidrome"
)

// retiredEnvConstructors are the provider constructors that read a server
// address from the environment. hideProviders blanks the config.toml
// sections, but an environment-built client bypassed it: the Lyrion one kept
// its lyrion:// source resolver registered on the player, so a track path
// with that prefix (a copied cliamp playlist, the resume state, IPC) still
// reached the named server.
var retiredEnvConstructors = map[string]bool{
	"lyrion.NewFromEnv":    true,
	"navidrome.NewFromEnv": true,
}

// TestRetiredServersAreNotBuiltFromTheEnvironment fails when production code
// in package main calls an environment constructor of a hidden server
// provider. The packages keep them; ddsonic does not call them.
func TestRetiredServersAreNotBuiltFromTheEnvironment(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && retiredEnvConstructors[pkg.Name+"."+sel.Sel.Name] {
				t.Errorf("%s: %s.%s builds a hidden server from the environment", fset.Position(sel.Pos()), pkg.Name, sel.Sel.Name)
			}
			return true
		})
	}
}

// With every variable set, the construction main keeps (from config.toml,
// after hideProviders) builds neither client, so no lyrion:// resolver is
// registered. The addresses are synthetic and never contacted: nothing here
// makes a request.
func TestHiddenServersIgnoreTheEnvironment(t *testing.T) {
	for k, v := range map[string]string{
		"NAVIDROME_URL": "http://192.0.2.1:4533", "NAVIDROME_USER": "u", "NAVIDROME_PASS": "p",
		"LYRION_URL": "http://192.0.2.1:9000", "LYRION_USER": "u", "LYRION_PASS": "p",
		"LYRION_SHOW_UNPLAYABLE": "true",
	} {
		t.Setenv(k, v)
	}
	cfg := config.Config{
		Navidrome: config.NavidromeConfig{URL: "http://192.0.2.2", User: "u", Password: "p"},
		Lyrion:    config.LyrionConfig{URL: "http://192.0.2.2"},
		Spotify:   config.SpotifyConfig{Enabled: true},
	}
	hideProviders(&cfg)
	if c := navidrome.NewFromConfig(cfg.Navidrome); c != nil {
		t.Error("a Navidrome client was built")
	}
	if c := lyrion.NewFromConfig(cfg.Lyrion); c != nil {
		t.Error("a Lyrion client was built")
	}
	if !cfg.Spotify.IsSet() {
		t.Error("Spotify lost its config")
	}
	if os.Getenv("LYRION_URL") == "" {
		t.Error("the environment was changed; ddsonic only ignores it")
	}
}
