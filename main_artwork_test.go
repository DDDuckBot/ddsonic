package main

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/artwork"
)

// Artwork loads only when it is on and the terminal draws images.
func TestArtworkLoaderGate(t *testing.T) {
	for _, tt := range []struct {
		name    string
		env     map[string]string
		enabled bool
		want    bool
	}{
		{"kitty", map[string]string{"TERM": "xterm-kitty"}, true, true},
		{"kitty, turned off", map[string]string{"TERM": "xterm-kitty"}, false, false},
		{"alacritty", map[string]string{"TERM": "alacritty"}, true, false},
		{"kitty in tmux", map[string]string{"TERM": "xterm-kitty", "TMUX": "x"}, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"TERM", "TMUX", "KITTY_WINDOW_ID", "TERM_PROGRAM"} {
				t.Setenv(k, tt.env[k])
			}
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			if got := artworkLoader(tt.enabled) != nil; got != tt.want {
				t.Errorf("loader = %v, want %v", got, tt.want)
			}
		})
	}
}

// The library lists Settings, where Artwork in Track Info is changed.
func TestLibraryListsSettings(t *testing.T) {
	if src := librarySources(nil, "", &catalogRuntime{providers: map[string]*providerSync{}}); !src.Settings {
		t.Error("the library has no Settings")
	}
}

// Track Info's ordinary remote artwork resolves its proxy as the lookups do
// (httpclient.EnvProxy): ALL_PROXY when the scheme's own variable is unset,
// the scheme's ahead of it, NO_PROXY's bypass, and an unreadable setting
// or SOCKS5 credentials refused before any connection, never direct. Its
// timeout and redirect policy are kept.
func TestArtworkClientHonoursTheProxyEnvironment(t *testing.T) {
	c := artworkClient()
	if c.Timeout != artworkFetchTimeout || c.CheckRedirect == nil {
		t.Errorf("client timeout %v, redirect policy set %v; want %v and NoDowngrade", c.Timeout, c.CheckRedirect != nil, artworkFetchTimeout)
	}
	for _, tc := range []struct {
		name, target string
		env          map[string]string
		dial         string // "": no connection at all
	}{
		{"no proxy", "https://art.example/cover.png", nil, "art.example:443"},
		{"ALL_PROXY http", "https://art.example/cover.png", map[string]string{"ALL_PROXY": "http://all.example:3128"}, "all.example:3128"},
		{"all_proxy socks5h", "https://art.example/cover.png", map[string]string{"all_proxy": "socks5h://all.example:1080"}, "all.example:1080"},
		{"HTTPS_PROXY ahead of ALL_PROXY", "https://art.example/cover.png", map[string]string{"HTTPS_PROXY": "http://https.example:3128", "ALL_PROXY": "socks5h://all.example:1080"}, "https.example:3128"},
		{"HTTP_PROXY, http image", "http://art.example/cover.png", map[string]string{"HTTP_PROXY": "http://http.example:3128"}, "http.example:3128"},
		{"ALL_PROXY, host in NO_PROXY", "https://art.example/cover.png", map[string]string{"ALL_PROXY": "http://all.example:3128", "NO_PROXY": "art.example"}, "art.example:443"},
		{"malformed ALL_PROXY", "https://art.example/cover.png", map[string]string{"ALL_PROXY": "http://%zz"}, ""},
		{"malformed HTTPS_PROXY, valid ALL_PROXY", "https://art.example/cover.png", map[string]string{"HTTPS_PROXY": "http://%zz", "ALL_PROXY": "http://all.example:3128"}, ""},
		{"SOCKS5 credentials", "https://art.example/cover.png", map[string]string{"ALL_PROXY": "socks5h://user:secret@all.example:1080"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProxyEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			tr, ok := artworkClient().Transport.(*http.Transport)
			if !ok {
				t.Fatalf("artwork transport is %T, not the environment-proxy transport", artworkClient().Transport)
			}
			rec := &dialRecorder{}
			tr.DialContext = rec.dial
			req, _ := http.NewRequest(http.MethodGet, tc.target, nil)
			if resp, err := tr.RoundTrip(req); err == nil {
				resp.Body.Close()
				t.Fatal("a reply arrived with no network")
			}
			if got := strings.Join(rec.dialed, ","); got != tc.dial {
				t.Errorf("dialed %q, want %q", got, tc.dial)
			}
		})
	}
}

// The loader main builds sends an ordinary remote image through the proxy
// the environment names, an HTTP proxy from ALL_PROXY or a SOCKS proxy
// alike, never around it. Both proxies are loopback and refuse.
func TestArtworkLoaderGoesThroughTheProxy(t *testing.T) {
	const image = "https://art.example/cover.png"
	for _, tc := range []struct {
		name  string
		proxy func(t *testing.T) (env string, seen func() string)
		want  string
	}{
		{"ALL_PROXY http", func(t *testing.T) (string, func() string) {
			addr, connects := connectRecorder(t)
			return "http://" + addr, func() string { return strings.Join(connects(), ",") }
		}, "CONNECT art.example:443"},
		{"ALL_PROXY socks5h", func(t *testing.T) (string, func() string) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ln.Close() })
			var accepted atomic.Int32
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					accepted.Add(1)
					c.Close()
				}
			}()
			return "socks5h://" + ln.Addr().String(), func() string {
				if accepted.Load() > 0 {
					return "socks connection"
				}
				return ""
			}
		}, "socks connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"TERM", "TMUX", "KITTY_WINDOW_ID", "TERM_PROGRAM"} {
				t.Setenv(k, "")
			}
			t.Setenv("TERM", "xterm-kitty")
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			clearProxyEnv(t)
			env, seen := tc.proxy(t)
			t.Setenv("ALL_PROXY", env)
			load := artworkLoader(true)
			if load == nil {
				t.Fatal("no loader")
			}
			if _, err := load(context.Background(), artwork.URLRef(image)); err == nil {
				t.Error("an image arrived through a proxy refusing it")
			}
			if got := seen(); got != tc.want {
				t.Errorf("proxy saw %q, want %q", got, tc.want)
			}
		})
	}
}

// The lookup's and the artwork's transports are built from a standard
// baseline, whatever http.DefaultTransport has been replaced with.
func TestEnvProxyTransportsNeedNoDefaultTransport(t *testing.T) {
	saved := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = saved })
	http.DefaultTransport = noNetwork{t}
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("building a transport panicked: %v", r)
		}
	}()
	if metadataTransport() == nil {
		t.Error("no metadata transport")
	}
	if _, ok := artworkClient().Transport.(*http.Transport); !ok {
		t.Error("artwork transport is not the environment-proxy transport")
	}
}
