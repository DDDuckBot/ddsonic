package httpclient

// ddsonic: EnvProxy for callers outside Streaming (the artwork guard, the
// MusicBrainz and Cover Art Archive clients). Proxy hosts are .example
// names: nothing here dials.

import (
	"net/url"
	"strings"
	"testing"
)

// malformedProxy fails to parse even as "http://" + itself, so
// golang.org/x/net/http/httpproxy would drop it as if it were unset.
const malformedProxy = "http://%zz"

// A proxy setting that applies to a request but cannot be read is an
// error, never a silent direct connection or a fall back to ALL_PROXY;
// one that does not apply (NO_PROXY, another scheme's) changes nothing.
func TestEnvProxyRefusesAnUnreadableProxy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		env    map[string]string
		target string
		want   string // the proxy host, "" for none
		err    bool
	}{
		{"malformed ALL_PROXY", map[string]string{"ALL_PROXY": malformedProxy}, "https://service.example/", "", true},
		{"malformed lowercase all_proxy", map[string]string{"all_proxy": malformedProxy}, "http://service.example/", "", true},
		{"malformed HTTPS_PROXY, valid ALL_PROXY", map[string]string{"HTTPS_PROXY": malformedProxy, "ALL_PROXY": "socks5h://all.example:1080"}, "https://service.example/", "", true},
		{"malformed https_proxy", map[string]string{"https_proxy": malformedProxy}, "https://service.example/", "", true},
		{"malformed HTTP_PROXY, http request", map[string]string{"HTTP_PROXY": malformedProxy}, "http://service.example/", "", true},
		{"malformed HTTPS_PROXY, host in NO_PROXY", map[string]string{"HTTPS_PROXY": malformedProxy, "NO_PROXY": "service.example"}, "https://service.example/", "", false},
		{"malformed ALL_PROXY, NO_PROXY=*", map[string]string{"ALL_PROXY": malformedProxy, "NO_PROXY": "*"}, "https://service.example/", "", false},
		{"malformed HTTP_PROXY, https request", map[string]string{"HTTP_PROXY": malformedProxy}, "https://service.example/", "", false},
		{"valid HTTPS_PROXY, malformed ALL_PROXY", map[string]string{"HTTPS_PROXY": "http://https.example:3128", "ALL_PROXY": malformedProxy}, "https://service.example/", "https.example:3128", false},
		{"ALL_PROXY", map[string]string{"ALL_PROXY": "socks5h://all.example:1080"}, "https://service.example/", "all.example:1080", false},
		{"HTTPS_PROXY ahead of ALL_PROXY", map[string]string{"HTTPS_PROXY": "http://https.example:3128", "ALL_PROXY": "socks5h://all.example:1080"}, "https://service.example/", "https.example:3128", false},
		{"ALL_PROXY, host in NO_PROXY", map[string]string{"ALL_PROXY": "socks5h://all.example:1080", "no_proxy": "service.example"}, "https://service.example/", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProxyEnv(t)
			t.Setenv("REQUEST_METHOD", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			target, _ := url.Parse(tc.target)
			p, err := EnvProxy(target)
			if tc.err {
				if err == nil {
					t.Fatalf("EnvProxy = %v, nil; want an error", p)
				}
				if strings.Contains(err.Error(), "%zz") {
					t.Errorf("error %q repeats the setting's value", err)
				}
				return
			}
			got := ""
			if p != nil {
				got = p.Host
			}
			if err != nil || got != tc.want {
				t.Errorf("EnvProxy = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
