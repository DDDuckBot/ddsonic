package main

// ddsonic (#302, Lean Duck): the direct-stream URL classification the
// player's buffered-URL matcher uses. A URL it accepts goes straight to the
// buffered download pipeline (seekable, gapless, the F14 spool guard)
// without the probe request, even when the server sends no length. The
// original classifier was the union of nine inactive provider packages'
// matchers; these rows pin what it accepted, family by family, including
// the parse, case and query edges, so the classification survives the
// packages.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/external/audiobookshelf"
	"github.com/bjarneo/cliamp/external/emby"
	"github.com/bjarneo/cliamp/external/jellyfin"
	"github.com/bjarneo/cliamp/external/lyrion"
	"github.com/bjarneo/cliamp/external/navidrome"
	"github.com/bjarneo/cliamp/external/plex"
	"github.com/bjarneo/cliamp/external/qobuz"
	"github.com/bjarneo/cliamp/external/tidal"
	"github.com/bjarneo/cliamp/external/yandex"
	"github.com/bjarneo/cliamp/player"
)

// originalBufferedProviderURL is main.isBufferedProviderURL as it was at
// af9695a6 (#302), calling the provider packages' own matchers: the rows
// were checked against both before main registered the player's copy.
func originalBufferedProviderURL(u string) bool {
	return navidrome.IsSubsonicStreamURL(u) ||
		jellyfin.IsStreamURL(u) ||
		emby.IsStreamURL(u) ||
		plex.IsStreamURL(u) ||
		qobuz.IsStreamURL(u) ||
		tidal.IsStreamURL(u) ||
		audiobookshelf.IsStreamURL(u) ||
		lyrion.IsStreamURL(u) ||
		yandex.IsStreamURL(u)
}

// directStreamRows are the original classification, by family. Hosts are
// reserved or loopback names; nothing is contacted.
var directStreamRows = []struct {
	family, url string
	want        bool
}{
	// Subsonic (Navidrome): the parsed path, lowercased, ends in one of
	// four endpoints. Query, fragment, scheme and host are not looked at.
	{"subsonic", "http://music.invalid/rest/stream?id=1&u=x&t=y", true},
	{"subsonic", "https://music.invalid/rest/stream.view?id=1", true},
	{"subsonic", "http://music.invalid/sub/rest/download?id=1", true},
	{"subsonic", "http://music.invalid/rest/download.view", true},
	{"subsonic", "HTTP://MUSIC.INVALID/REST/Stream.VIEW", true},
	{"subsonic", "http://music.invalid/rest%2Fstream", true}, // the parsed path is decoded
	{"subsonic", "ftp://music.invalid/rest/stream", true},
	{"subsonic", "/srv/rest/stream", true}, // no scheme: the player asks only for URLs
	{"subsonic", "http://music.invalid/rest/streams", false},
	{"subsonic", "http://music.invalid/rest/stream/", false},
	{"subsonic", "http://music.invalid/rest/stream.mp3", false},
	{"subsonic", "http://music.invalid/reststream", false},
	{"subsonic", "http://music.invalid/rest/getCoverArt.view", false},
	{"subsonic", "http://music.invalid/x?p=/rest/stream", false},
	{"subsonic", "http://music.invalid/x#/rest/stream", false},
	{"subsonic", "http://music.invalid/rest/stream%zz", false}, // does not parse
	{"subsonic", "http://[::1/rest/stream", false},             // does not parse

	// Jellyfin and Emby (embyapi): the parsed path, lowercased, holds
	// "/items/" and ends in "/download".
	{"emby", "http://media.invalid/Items/abc123/Download?api_key=k", true},
	{"emby", "http://media.invalid/emby/Items/abc/Download", true},
	{"emby", "http://media.invalid/items/abc/download", true},
	{"emby", "http://media.invalid/items/download", true}, // one "/" serves both
	{"emby", "http://media.invalid/Items/abc/Download/", false},
	{"emby", "http://media.invalid/Items/abc/Downloads", false},
	{"emby", "http://media.invalid/Item/abc/Download", false},
	{"emby", "http://media.invalid/Items/abc/Stream", false},
	{"emby", "http://media.invalid/x?p=/Items/a/Download", false},
	{"emby", "http://media.invalid/Items/a/Download%zz", false},

	// Plex: the parsed path, lowercased, holds "/library/parts/".
	{"plex", "http://plex.invalid:32400/library/parts/1/2/file.flac?X-Plex-Token=t", true},
	{"plex", "http://plex.invalid/Library/Parts/1/f", true},
	{"plex", "http://plex.invalid/x/library/parts/", true},
	{"plex", "http://plex.invalid/library/parts", false},
	{"plex", "http://plex.invalid/library/part/1", false},
	{"plex", "http://plex.invalid/library/metadata/1", false},
	{"plex", "http://plex.invalid/?p=/library/parts/1", false},
	{"plex", "http://plex.invalid/library/parts/%zz", false},

	// Audiobookshelf: the parsed path, lowercased, holds "/api/items/"
	// and "/file/", in either order.
	{"audiobookshelf", "http://abs.invalid/api/items/li_1/file/123?token=t", true},
	{"audiobookshelf", "http://abs.invalid/API/Items/x/FILE/1", true},
	{"audiobookshelf", "http://abs.invalid/file/1/api/items/", true},
	{"audiobookshelf", "http://abs.invalid/api/items/x/files/1", false},
	{"audiobookshelf", "http://abs.invalid/api/item/x/file/1", false},
	{"audiobookshelf", "http://abs.invalid/api/items/x/cover", false},
	{"audiobookshelf", "http://abs.invalid/api/items/x?f=/file/1", false},
	{"audiobookshelf", "http://abs.invalid/api/items/x/file/%zz", false},

	// Lyrion: the parsed path, case as given, starts "/music/", and its
	// last "/download" is not at the start of the rest and is followed by
	// nothing or a format extension.
	{"lyrion", "http://lms.invalid:9000/music/123/download", true},
	{"lyrion", "http://lms.invalid/music/123/download.mp3", true},
	{"lyrion", "http://lms.invalid/music/123/download?player=aa", true},
	{"lyrion", "http://lms.invalid/music/1/download.mp3/download.flac", true},
	{"lyrion", "http://lms.invalid/music/a/b/download.", true},
	{"lyrion", "http://lms.invalid/Music/123/download", false},
	{"lyrion", "http://lms.invalid/music/123/DOWNLOAD", false},
	{"lyrion", "http://lms.invalid/music//download", false},
	{"lyrion", "http://lms.invalid/music/download", false},
	{"lyrion", "http://lms.invalid/music/1/downloadx", false},
	{"lyrion", "http://lms.invalid/music/1/download/", false},
	{"lyrion", "http://lms.invalid/x/music/1/download", false},
	{"lyrion", "http://lms.invalid/music/1/cover.jpg", false},
	{"lyrion", "http://lms.invalid/music/1/download%zz", false},

	// Yandex Music: the raw string, case as given, holds one of three
	// substrings anywhere, query included. It is not parsed.
	{"yandex", "https://api.music.yandex.net/get-mp3/a/b", true},
	{"yandex", "https://s1.strm.yandex.net/x/y", true},
	{"yandex", "https://s130.music.yandex.ru/get-mp3/hash/1", true},
	{"yandex", "https://example.invalid/?u=https://api.music.yandex.net/get-x", true},
	{"yandex", "https://example.invalid/a.strm.yandex.net/", true},
	{"yandex", "%zz.strm.yandex.net/", true}, // unparseable, still a substring
	{"yandex", "https://API.music.yandex.net/get-mp3", false},
	{"yandex", "https://example.invalid/get-mp3/abc", false},
	{"yandex", "https://music.yandex.ru/get-mp3/x", false},
	{"yandex", "https://strm.yandex.net/x", false},
	{"yandex", "https://s1.strm.yandex.net", false},
	{"yandex", "https://s1.music.yandex.ru/download/x", false},

	// Qobuz and Tidal matched only URLs their own provider resolved in
	// this process. ddsonic constructs neither (hideProviders), so their
	// registries are empty and they matched nothing.
	{"qobuz", "https://streaming-qobuz-std.akamaized.net/file?uid=1&eid=2", false},
	{"tidal", "https://sp-pr-cf.audio.tidal.com/mediatracks/x/0.flac", false},

	// Neither: an ordinary stream or file.
	{"none", "http://radio.invalid/live.mp3", false},
	{"none", "http://radio.invalid:8000/stream", false},
	{"none", "https://cdn.invalid/podcast/episode.m4a?sig=x", false},
	{"none", "", false},
}

func TestDirectStreamRowsAreTheOriginalClassification(t *testing.T) {
	for _, r := range directStreamRows {
		if got := originalBufferedProviderURL(r.url); got != r.want {
			t.Errorf("%s %q: original %v, want %v", r.family, r.url, got, r.want)
		}
		if got := player.IsBufferedStreamURL(r.url); got != r.want {
			t.Errorf("%s %q: player %v, want %v", r.family, r.url, got, r.want)
		}
	}
}

// directStreamCorpus crosses schemes, hosts, endpoint paths in several
// cases, and query, fragment and escape suffixes, for a differential
// beyond the rows.
func directStreamCorpus() []string {
	schemes := []string{"http://", "https://", "HTTP://", "ftp://", "//", ""}
	hosts := []string{"h.invalid", "127.0.0.1:1", "[::1]:9", "[::1", "api.music.yandex.net", "s1.strm.yandex.net", "s2.music.yandex.ru", "API.MUSIC.YANDEX.NET"}
	paths := []string{
		"", "/", "/rest/stream", "/rest/stream.view", "/rest/download", "/rest/download.view", "/rest/streams", "/rest/stream/",
		"/Items/a/Download", "/items/download", "/Items/a/Download/", "/emby/items/x/download.mp3",
		"/library/parts/1/f.flac", "/library/parts", "/Library/Parts/",
		"/api/items/a/file/1", "/api/items/a/files/1", "/file/1/api/items/",
		"/music/1/download", "/music/1/download.flac", "/music//download", "/music/download", "/music/1/downloadx", "/Music/1/download",
		"/get-mp3/a", "/a.strm.yandex.net/", "/rest%2Fstream", "/live.mp3", "/x%zz",
	}
	suffixes := []string{"", "?id=1", "?p=/rest/stream", "?u=//api.music.yandex.net/get-a", "#/library/parts/", "%zz", "?a=%zz", "/", ".mp3"}
	var out []string
	for _, s := range schemes {
		for _, h := range hosts {
			for _, p := range paths {
				for _, q := range suffixes {
					out = append(out, s+h+p+q)
				}
			}
		}
	}
	for _, p := range paths {
		for _, q := range suffixes {
			out = append(out, p+q, upper(p)+q)
		}
	}
	return out
}

func upper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'a' <= c && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

func TestDirectStreamCorpusMatchesTheOriginal(t *testing.T) {
	corpus := directStreamCorpus()
	accepted := 0
	for _, u := range corpus {
		want := originalBufferedProviderURL(u)
		if want {
			accepted++
		}
		if got := player.IsBufferedStreamURL(u); got != want {
			t.Errorf("%q: player %v, original %v", u, got, want)
		}
	}
	// Both answers occur in quantity, so agreement is not vacuous.
	if accepted < 100 || len(corpus)-accepted < 100 {
		t.Errorf("corpus of %d accepted %d", len(corpus), accepted)
	}
	t.Logf("corpus %d, accepted %d", len(corpus), accepted)
}

// Production code in package main registers the player's classifier, and
// only it, as the buffered-URL matcher.
func TestMainRegistersTheDirectStreamClassifier(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var registered []string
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
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "RegisterBufferedURLMatcher" && len(call.Args) == 1 {
				arg := "?"
				if a, ok := call.Args[0].(*ast.SelectorExpr); ok {
					if pkg, ok := a.X.(*ast.Ident); ok {
						arg = pkg.Name + "." + a.Sel.Name
					}
				}
				registered = append(registered, arg)
			}
			return true
		})
	}
	if len(registered) != 1 || registered[0] != "player.IsBufferedStreamURL" {
		t.Errorf("buffered-URL matchers registered: %q, want only player.IsBufferedStreamURL", registered)
	}
}
