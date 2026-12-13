package main

// ddsonic (#302, Lean Duck): the inactive providers' code is not part of
// the executable. Seven were retired with their code
// (docs/ddsonic/retired-providers.md); Navidrome, Plex and Jellyfin, with
// the helpers only they use, stay in the source tree for a future
// admission, unlinked. Tests may still import the kept ones.

import (
	"go/build"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/bjarneo/cliamp"

// inactiveProviderPackages must not be reachable from package main's
// production code. The first three, and the helpers, are kept on disk.
var inactiveProviderPackages = []string{
	modulePath + "/external/navidrome",
	modulePath + "/external/plex",
	modulePath + "/external/jellyfin",
	modulePath + "/internal/embyapi",
	modulePath + "/internal/netdiag",
	modulePath + "/external/audiobookshelf",
	modulePath + "/external/emby",
	modulePath + "/external/lyrion",
	modulePath + "/external/podcast",
	modulePath + "/external/qobuz",
	modulePath + "/external/tidal",
	modulePath + "/external/yandex",
}

// productionImports walks the module's packages that package main imports,
// directly or not, without test files, for this build's platform and tags.
func productionImports(t *testing.T) map[string][]string {
	t.Helper()
	ctx := build.Default
	importedBy := map[string][]string{}
	seen := map[string]bool{}
	var walk func(path, dir, from string)
	walk = func(path, dir, from string) {
		if from != "" {
			importedBy[path] = append(importedBy[path], from)
		}
		if seen[path] {
			return
		}
		seen[path] = true
		var pkg *build.Package
		var err error
		if dir != "" {
			pkg, err = ctx.ImportDir(dir, 0)
		} else {
			pkg, err = ctx.Import(path, ".", 0)
		}
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for _, imp := range pkg.Imports {
			if imp == modulePath || strings.HasPrefix(imp, modulePath+"/") {
				walk(imp, "", path)
			}
		}
	}
	walk(modulePath, ".", "")
	return importedBy
}

func TestProductionDoesNotLinkInactiveProviders(t *testing.T) {
	importedBy := productionImports(t)
	for _, p := range inactiveProviderPackages {
		if from, ok := importedBy[p]; ok {
			slices.Sort(from)
			t.Errorf("%s is linked: imported by %v", p, slices.Compact(from))
		}
	}
	// The walk sees the packages that are linked: Spotify, Local and Radio.
	for _, p := range []string{"/external/spotify", "/external/local", "/external/radio", "/player", "/config"} {
		if _, ok := importedBy[modulePath+p]; !ok {
			t.Errorf("%s is not seen: the walk is broken", modulePath+p)
		}
	}
}

// The kept packages stay in the source tree, for a future admission.
func TestKeptProviderSourcesStay(t *testing.T) {
	for _, p := range inactiveProviderPackages[:5] {
		if _, err := build.Default.Import(p, ".", 0); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}
