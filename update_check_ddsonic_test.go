package main

// ddsonic (#274, Omakase IV §17.3): update-check, against a fake transport.
// Nothing here reaches GitHub or any other host.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub is a RoundTripper that records each request and answers with
// status and body. It never dials.
type fakeGitHub struct {
	mu       sync.Mutex
	requests []*http.Request
	status   int
	body     string
	header   http.Header
	err      error
}

func (f *fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	h := f.header
	if h == nil {
		h = http.Header{}
	}
	return &http.Response{
		StatusCode: f.status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    req,
	}, nil
}

func (f *fakeGitHub) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func latestJSON(tag string) string {
	return `{"tag_name":"` + tag + `","prerelease":false,"draft":false,"html_url":"https://example.invalid/not-used"}`
}

func testChecker(f *fakeGitHub, allow func() error) *updateChecker {
	return &updateChecker{
		client: &http.Client{Transport: f, CheckRedirect: noRedirects},
		allow:  allow,
	}
}

func TestUpdateCheckRefusedByNetworkPolicySendsNothing(t *testing.T) {
	f := &fakeGitHub{status: 200, body: latestJSON("v9.9.9")}
	refusal := errors.New("offline: network use refused")
	_, err := testChecker(f, func() error { return refusal }).check(context.Background(), "v1.2.0")
	if !errors.Is(err, refusal) {
		t.Fatalf("err = %v, want the policy's refusal", err)
	}
	if !strings.Contains(err.Error(), "update check not sent") {
		t.Errorf("err = %q, want it to say nothing was sent", err)
	}
	if n := f.count(); n != 0 {
		t.Errorf("%d requests sent, want none", n)
	}
}

func TestUpdateCheckSendsOneBoundedRequestForLatestStable(t *testing.T) {
	f := &fakeGitHub{status: 200, body: latestJSON("v1.2.0")}
	if _, err := testChecker(f, nil).check(context.Background(), "v1.2.0"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(); n != 1 {
		t.Fatalf("%d requests sent, want exactly 1", n)
	}
	req := f.requests[0]
	if req.Method != http.MethodGet || req.URL.String() != "https://api.github.com/repos/DaphnisDuck/ddsonic/releases/latest" {
		t.Errorf("request = %s %s", req.Method, req.URL)
	}
	if got := req.Header.Get("Accept"); got != "application/vnd.github+json" {
		t.Errorf("Accept = %q", got)
	}
	if got := req.Header.Get("User-Agent"); !strings.HasPrefix(got, "ddsonic/") {
		t.Errorf("User-Agent = %q, want ddsonic's own", got)
	}
	if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
		t.Errorf("request carries credentials: %v", req.Header)
	}
	if _, ok := req.Context().Deadline(); !ok {
		t.Errorf("request has no deadline")
	}
}

// The forms come from tools/version.sh (source builds), packaging/release.sh
// (release and release-candidate builds) and the Makefile ("dev").
func TestUpdateCheckInterpretsThisBuildsVersion(t *testing.T) {
	const page = "https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.2.0"
	for _, tt := range []struct {
		current string
		newer   bool
		want    []string
	}{
		// Release builds.
		{"v1.2.0", false, []string{"v1.2.0 is up to date"}},
		{"v1.1.0", true, []string{"v1.2.0", "is available", "this build is v1.1.0", page}},
		{"v1.3.0", false, []string{"v1.3.0", "newer than the latest stable release, v1.2.0"}},
		{"v0.10.0", false, []string{"v0.10.0", "newer than"}}, // against v0.9.0, below
		// Detached development builds: after a stable tag, not before it.
		{"v1.2.0-56-g1a2b3c4", false, []string{"development build", "56 commits after v1.2.0", "no newer stable release"}},
		{"v1.2.0-56-g1a2b3c4-dirty", false, []string{"development build", "56 commits after v1.2.0", "local changes"}},
		{"v1.2.0-dirty", false, []string{"development build", "v1.2.0 with local changes"}},
		{"v1.1.0-3-gabcdef0", true, []string{"development build", "3 commits after v1.1.0", "v1.2.0", "is available", page}},
		{"v1.3.0-2-gabcdef0", false, []string{"development build", "after v1.3.0", "newer than the latest stable release, v1.2.0"}},
		// Release candidates, and development builds whose only tag is one.
		{"v1.2.0-rc.1", true, []string{"pre-release", "v1.2.0", "is available", page}},
		{"v1.3.0-rc.1", false, []string{"pre-release of v1.3.0", "latest stable release is v1.2.0"}},
		{"v1.2.0-rc.1-4-gabcdef0", true, []string{"development build", "v1.2.0-rc.1", "is available", page}},
		{"v1.3.0-rc.1-4-gabcdef0", false, []string{"development build", "4 commits after v1.3.0-rc.1", "latest stable release is v1.2.0"}},
		// No version to compare.
		{"dev", false, []string{`"dev"`, "cannot be compared", "latest stable release is v1.2.0", page}},
		{"", false, []string{`"dev"`, "cannot be compared"}},
		{"1a2b3c4", false, []string{`"1a2b3c4"`, "cannot be compared"}},
		{"1a2b3c4-dirty", false, []string{`"1a2b3c4-dirty"`, "cannot be compared"}},
		{"v1.2", false, []string{`"v1.2"`, "cannot be compared"}},
	} {
		latest := releaseVersion{1, 2, 0}
		if tt.current == "v0.10.0" {
			latest = releaseVersion{0, 9, 0}
		}
		got := interpretUpdate(tt.current, latest)
		if got.newer != tt.newer {
			t.Errorf("%q against %v: newer = %v, want %v (%q)", tt.current, latest, got.newer, tt.newer, got.message)
		}
		for _, w := range tt.want {
			if !strings.Contains(got.message, w) {
				t.Errorf("%q against %v: message %q lacks %q", tt.current, latest, got.message, w)
			}
		}
	}
}

func TestUpdateCheckAcceptsOnlyAStableLatestRelease(t *testing.T) {
	for _, tt := range []struct {
		name, body string
	}{
		{"pre-release tag", latestJSON("v1.3.0-rc.1")},
		{"marked pre-release", `{"tag_name":"v1.3.0","prerelease":true}`},
		{"draft", `{"tag_name":"v1.3.0","draft":true}`},
		{"other tag", latestJSON("nightly")},
		{"no tag", `{}`},
		{"tag with markup", latestJSON(`v1.3.0\u001b[2J`)},
	} {
		f := &fakeGitHub{status: 200, body: tt.body}
		_, err := testChecker(f, nil).check(context.Background(), "v1.2.0")
		if err == nil || !strings.Contains(err.Error(), "not a stable version") {
			t.Errorf("%s: err = %v, want a refusal of the tag", tt.name, err)
		}
	}
}

func TestUpdateCheckSaysWhyThereIsNoAnswer(t *testing.T) {
	limited := http.Header{"X-Ratelimit-Remaining": []string{"0"}}
	for _, tt := range []struct {
		name string
		f    *fakeGitHub
		want string
	}{
		{"no release", &fakeGitHub{status: 404, body: `{"message":"Not Found"}`}, "GitHub lists no stable release of ddsonic"},
		{"rate limit", &fakeGitHub{status: 403, header: limited, body: `{}`}, "GitHub's request limit was reached: try update-check again later"},
		{"secondary limit", &fakeGitHub{status: 429, header: http.Header{"Retry-After": []string{"60"}}, body: `{}`}, "request limit was reached"},
		{"forbidden", &fakeGitHub{status: 403, body: `{}`}, "GitHub answered 403"},
		{"server error", &fakeGitHub{status: 502, body: `bad gateway`}, "GitHub answered 502"},
		{"moved", &fakeGitHub{status: 301, header: http.Header{"Location": []string{"https://api.github.com/repositories/1/releases/latest"}}}, "GitHub answered 301"},
		{"unreachable", &fakeGitHub{err: errors.New("dial tcp: lookup api.github.com: no such host")}, "could not reach GitHub to check for updates: "},
		{"not JSON", &fakeGitHub{status: 200, body: `<html>`}, "GitHub's answer is not a release"},
		{"oversized", &fakeGitHub{status: 200, body: `{"tag_name":"v1.2.0","body":"` + strings.Repeat("x", 1<<20) + `"}`}, "larger than a release"},
	} {
		_, err := testChecker(tt.f, nil).check(context.Background(), "v1.2.0")
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
		if n := tt.f.count(); n != 1 {
			t.Errorf("%s: %d requests, want 1 (no retry, no redirect followed)", tt.name, n)
		}
	}
}

// useChecker makes update-check use f for the test, as build version current.
func useChecker(t *testing.T, f *fakeGitHub, current string) {
	t.Helper()
	savedChecker, savedVersion := defaultUpdateChecker, version
	t.Cleanup(func() { defaultUpdateChecker, version = savedChecker, savedVersion })
	defaultUpdateChecker, version = testChecker(f, nil), current
}

func TestUpdateCheckCommandPrintsWhatItFound(t *testing.T) {
	soundsConfigDir(t)
	f := &fakeGitHub{status: 200, body: latestJSON("v1.3.0")}
	useChecker(t, f, "v1.2.0-56-g1a2b3c4")
	out, err := runSoundsCLI(t, "update-check")
	if err != nil {
		t.Fatal(err)
	}
	want := "This is a development build, 56 commits after v1.2.0 (v1.2.0-56-g1a2b3c4). ddsonic v1.3.0 is available: https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.3.0\n"
	if out != want {
		t.Errorf("output %q, want %q", out, want)
	}
	if n := f.count(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestUpdateCheckCommandTakesNoArguments(t *testing.T) {
	soundsConfigDir(t)
	f := &fakeGitHub{status: 200, body: latestJSON("v1.3.0")}
	useChecker(t, f, "v1.2.0")
	for _, args := range [][]string{{"update-check", "now"}, {"update-check", "--prerelease"}, {"update-check", "--install"}} {
		_, err := runSoundsCLI(t, args...)
		if err == nil {
			t.Errorf("%q: no error", args)
		}
	}
	if n := f.count(); n != 0 {
		t.Errorf("%d requests sent for refused arguments, want none", n)
	}
}

func TestUpdateCheckCommandErrorsGoToTheCaller(t *testing.T) {
	soundsConfigDir(t)
	f := &fakeGitHub{status: 404, body: `{}`}
	useChecker(t, f, "v1.2.0")
	out, err := runSoundsCLI(t, "update-check")
	if err == nil || err.Error() != "GitHub lists no stable release of ddsonic" || out != "" {
		t.Errorf("out %q, err %v", out, err)
	}
}

// The client update-check ships with follows no redirect: a moved answer is
// one request, reported, not a second request somewhere else.
func TestUpdateCheckShippedClientMakesOneRequest(t *testing.T) {
	f := &fakeGitHub{status: 302, header: http.Header{"Location": []string{"https://example.invalid/elsewhere"}}}
	client := *defaultUpdateChecker.client
	client.Transport = f
	_, err := (&updateChecker{client: &client, allow: defaultUpdateChecker.allow}).check(context.Background(), "v1.2.0")
	if err == nil || !strings.Contains(err.Error(), "GitHub answered 302") {
		t.Errorf("err = %v", err)
	}
	if n := f.count(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}
