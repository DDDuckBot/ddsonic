package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/ui/model"
)

// fakeServices answers MusicBrainz and Cover Art Archive requests in
// process, records them, and never reaches a network.
type fakeServices struct {
	mu   sync.Mutex
	reqs []recordedReq
}

type recordedReq struct {
	url, ua string
	at      time.Time
}

const fakeReleaseID = "11111111-2222-4333-8444-555555555555"

func (f *fakeServices) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, recordedReq{url: req.URL.String(), ua: req.Header.Get("User-Agent"), at: time.Now()})
	f.mu.Unlock()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req}
	switch {
	case strings.HasPrefix(req.URL.Path, "/ws/2/release/"):
		resp.Header.Set("Content-Type", "application/json")
		resp.Body = io.NopCloser(strings.NewReader(`{"id":"` + fakeReleaseID + `","title":"Synthetic Album"}`))
	case strings.HasPrefix(req.URL.Path, "/release/"):
		resp.Header.Set("Content-Type", "image/png")
		resp.Body = io.NopCloser(strings.NewReader("not decoded here"))
	default:
		resp.StatusCode = http.StatusNotFound
		resp.Body = io.NopCloser(strings.NewReader(""))
	}
	return resp, nil
}

func (f *fakeServices) recorded() []recordedReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedReq(nil), f.reqs...)
}

// noNetwork fails the test on any request.
type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	n.t.Errorf("request sent before opting in: %s", req.URL)
	return nil, http.ErrHandlerTimeout
}

// Built while metadata_enrichment is off, as main builds it so Settings can
// turn it on, the lookup sends nothing: not as it is built, wired, or
// closed, and hands the program nothing.
func TestMetadataLookupWiredOffSendsNothing(t *testing.T) {
	var m model.Model
	m.SetMetadataEnrichment(false)
	sent := make(chan tea.Msg, 1)
	if err := wireMetadataLookup(&m, func(msg tea.Msg) { sent <- msg }, noNetwork{t}); err != nil {
		t.Fatal(err)
	}
	m.CloseMetadataLookup()
	select {
	case msg := <-sent:
		t.Errorf("handed the program %T while off", msg)
	default:
	}
}

// On, the service names the documented HTTPS hosts and the project's
// User-Agent: a known release ID goes to MusicBrainz, and its verified
// release's front cover to the Cover Art Archive.
func TestMetadataServiceUsesDocumentedHTTPSEndpoints(t *testing.T) {
	fake := &fakeServices{}
	svc, err := metadataService(fake)
	if err != nil || svc == nil {
		t.Fatalf("metadataService = %v, %v", svc, err)
	}
	res, err := svc.Resolve(context.Background(), musicbrainz.Query{Source: "local", ReleaseID: fakeReleaseID})
	if err != nil || res.Release == nil {
		t.Fatalf("Resolve = %+v, %v; want a verified release", res, err)
	}
	if _, err := svc.FrontCover(context.Background(), res.Release); err != nil {
		t.Fatalf("FrontCover: %v", err)
	}
	got := fake.recorded()
	want := []string{
		"https://musicbrainz.org/ws/2/release/" + fakeReleaseID + "?fmt=json&inc=artist-credits+release-groups",
		"https://coverartarchive.org/release/" + fakeReleaseID + "/front-500",
	}
	if len(got) != len(want) {
		t.Fatalf("requests = %+v, want %d", got, len(want))
	}
	for i := range want {
		if got[i].url != want[i] {
			t.Errorf("request %d = %s, want %s", i, got[i].url, want[i])
		}
		if got[i].ua != appmeta.UserAgent() || !strings.Contains(got[i].ua, "https://github.com/DaphnisDuck/ddsonic") {
			t.Errorf("request %d User-Agent = %q, want the project's %q", i, got[i].ua, appmeta.UserAgent())
		}
	}
}

// Every service the app builds shares one gate per service: two of them
// asking MusicBrainz start at least a second apart, and the Cover Art
// Archive has a gate of its own.
func TestMetadataServicesShareOneGatePerService(t *testing.T) {
	fake := &fakeServices{}
	a, errA := metadataService(fake)
	b, errB := metadataService(fake)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	ctx := context.Background()
	q := musicbrainz.Query{Source: "local", ReleaseID: fakeReleaseID}
	resA, err := a.Resolve(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Resolve(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := b.FrontCover(ctx, resA.Release); err != nil {
		t.Fatal(err)
	}
	got := fake.recorded()
	if len(got) < 3 {
		t.Fatalf("requests = %d, want 3", len(got))
	}
	// The gates are the process's: an earlier test may have used a slot, so
	// only the spacing between this test's own requests is checked.
	if gap := got[1].at.Sub(got[0].at); gap < musicbrainz.DefaultRateInterval-50*time.Millisecond {
		t.Errorf("second MusicBrainz request %v after the first, want at least %v", gap, musicbrainz.DefaultRateInterval)
	}
	if !strings.HasPrefix(got[2].url, "https://coverartarchive.org/") {
		t.Fatalf("third request = %s, want the Cover Art Archive", got[2].url)
	}
}

// hangingTransport holds every request until its context ends, as a
// stalled connection would.
type hangingTransport struct{ started chan struct{} }

func (h hangingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	h.started <- struct{}{}
	<-req.Context().Done()
	return nil, req.Context().Err()
}

// Quitting with a lookup stalled on the network does not wait for the
// network: Close cancels it, returns promptly and delivers nothing.
func TestMetadataLookupTeardownIsBounded(t *testing.T) {
	h := hangingTransport{started: make(chan struct{}, 1)}
	svc, err := metadataService(h)
	if err != nil {
		t.Fatal(err)
	}
	delivered := make(chan musicbrainz.Result, 1)
	s, err := musicbrainz.NewSession(musicbrainz.SessionConfig{
		Resolver: svc,
		Deliver:  func(r musicbrainz.Result) { delivered <- r },
		Enabled:  func() bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Request(musicbrainz.Query{Source: "local", Artist: "Synthetic Artist", Title: "Synthetic Title"})
	select {
	case <-h.started:
	case <-time.After(5 * time.Second): // at most a gate slot away
		t.Fatal("the lookup never reached the transport")
	}
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close waited on the stalled request")
	}
	select {
	case r := <-delivered:
		t.Fatalf("delivered %+v after Close", r)
	default:
	}
}
