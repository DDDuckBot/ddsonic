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
	"github.com/bjarneo/cliamp/external/navidrome"
)

// retiredEnvConstructors are the provider constructors that read a server
// address from the environment. hideProviders blanks the config.toml
// sections, but an environment-built client bypassed it: the Lyrion one kept
// its lyrion:// source resolver registered on the player, so a track path
// with that prefix (a copied cliamp playlist, the resume state, IPC) still
// reached the named server. The lyrion package was retired since (#302);
// its name stays listed so that it is not wired back from the environment.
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

// With every variable set, the kept Navidrome package builds no client from
// the configuration the environment would have filled, and the loaded
// configuration is untouched. main builds no Navidrome client at all, and
// Lyrion's code was retired (#302; TestProductionDoesNotLinkInactiveProviders).
// The addresses are synthetic and never contacted: nothing here makes a
// request.
func TestHiddenServersIgnoreTheEnvironment(t *testing.T) {
	for k, v := range map[string]string{
		"NAVIDROME_URL": "http://192.0.2.1:4533", "NAVIDROME_USER": "u", "NAVIDROME_PASS": "p",
		"LYRION_URL": "http://192.0.2.1:9000", "LYRION_USER": "u", "LYRION_PASS": "p",
		"LYRION_SHOW_UNPLAYABLE": "true",
	} {
		t.Setenv(k, v)
	}
	cfg := config.Config{Spotify: config.SpotifyConfig{Enabled: true}}
	hideProviders(&cfg)
	if c := navidrome.NewFromConfig(config.NavidromeConfig{}); c != nil {
		t.Error("a Navidrome client was built")
	}
	if !cfg.Spotify.IsSet() {
		t.Error("Spotify lost its config")
	}
	if os.Getenv("LYRION_URL") == "" {
		t.Error("the environment was changed; ddsonic only ignores it")
	}
}
