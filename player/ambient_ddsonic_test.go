package player

// ddsonic: ambient recordings (#47) play through the ordinary pipeline. The
// first play downloads the recording under a load (loading_factory_ddsonic.go),
// so Stop or a newer request stops the download; a preload downloads
// nothing. Once open, it loops without a gap.

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/ambient/ambienttest"
)

// ambientPlayer is a model player that plays the test recording from a
// local server.
func ambientPlayer(t *testing.T) (*Player, *otoModel, ambient.Recording, []byte, *ambienttest.Server) {
	t.Helper()
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	data, rec := ambienttest.Ogg(t)
	srv := ambienttest.NewServer(t, map[string][]byte{rec.File: data})
	store := &ambient.Store{Dir: filepath.Join(t.TempDir(), "sounds"), Endpoint: srv.URL}
	p.RegisterLoadingStreamerFactory(ambient.Scheme, ambient.Factory(store, []ambient.Recording{rec}))
	return p, m, rec, data, srv
}

// What the device plays is the recording, then the recording again from
// its first frame, unchanged at each join: the fixture's rate is the
// player's, so nothing is resampled, and nothing is mixed in. Only the
// shared bus's common headroom scales it (#330).
func TestAmbientLoopsThroughThePlayer(t *testing.T) {
	p, m, rec, data, _ := ambientPlayer(t)
	once := ambienttest.Frames(t, data)
	if err := p.PlayAt(ambient.URI(rec), 0, 0); err != nil {
		t.Fatal(err)
	}
	if p.Duration() != 0 || !p.IsPlaying() {
		t.Errorf("Duration %v, playing %v; want no length, playing", p.Duration(), p.IsPlaying())
	}
	for len(m.out) < 4*len(once) {
		m.step()
	}
	// The track starts after the device's silence: as many silent frames
	// before its first sound as the recording itself begins with.
	lead := 0
	for once[lead] == ([2]float64{}) {
		lead++
	}
	start := 0
	for m.out[start] == ([2]float64{}) {
		start++
	}
	heard := m.out[start-lead:]
	want := 2*len(once) + len(once)/2
	if len(heard) < want {
		t.Fatalf("heard %d frames, want %d", len(heard), want)
	}
	for i := range want {
		// #330: exactly the recording, through the common headroom once.
		f := once[i%len(once)]
		f = [2]float64{f[0] * reserve, f[1] * reserve}
		if heard[i] != f {
			t.Fatalf("frame %d (pass %d, frame %d) is %v, want %v", i, i/len(once)+1, i%len(once), heard[i], f)
		}
	}
}

// A download that is no longer wanted stops: by Stop, by a newer playback
// request. The request is refused quietly, and nothing starts playing.
func TestAmbientDownloadStopsWhenUnwanted(t *testing.T) {
	for _, c := range []struct {
		name   string
		start  func(p *Player, path string) error
		unwant func(p *Player)
	}{
		{"stop", func(p *Player, path string) error {
			return p.PlayAtForGeneration(path, 0, 0, 1)
		}, func(p *Player) { p.Stop() }},
		{"newer request", func(p *Player, path string) error {
			return p.PlayAtForGeneration(path, 0, 0, 1)
		}, func(p *Player) { p.SetPlaybackGeneration(2) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, _, rec, _, srv := ambientPlayer(t)
			p.SetPlaybackGeneration(1)
			requested, gone, over := make(chan struct{}), make(chan struct{}), make(chan struct{})
			t.Cleanup(func() { close(over) }) // before the server closes
			srv.Serve(func(w http.ResponseWriter, r *http.Request) bool {
				close(requested)
				select {
				case <-r.Context().Done():
					close(gone)
				case <-over:
				}
				return true
			})
			done := make(chan error, 1)
			go func() { done <- c.start(p, ambient.URI(rec)) }()
			<-requested
			c.unwant(p)
			select {
			case <-gone:
			case <-time.After(5 * time.Second):
				t.Fatal("the download went on")
			}
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("request returned %v, want nil: it was superseded, not failed", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the request did not return")
			}
			if p.IsPlaying() || p.HasPreload() {
				t.Errorf("playing %v, preload %v after the request was dropped", p.IsPlaying(), p.HasPreload())
			}
		})
	}
}

// A recording queued next is not preloaded: a preload, with or without a
// generation, fails at once without a request and arms nothing, so the queue
// reaches the recording by an ordinary play, which downloads it.
func TestAmbientPreloadRequestsNothing(t *testing.T) {
	p, _, rec, _, srv := ambientPlayer(t)
	path := ambient.URI(rec)
	for name, preload := range map[string]func() error{
		"Preload":              func() error { return p.Preload(path, 0) },
		"PreloadForGeneration": func() error { return p.PreloadForGeneration(path, 0, p.BeginPreload()) },
	} {
		if err := preload(); !errors.Is(err, errOpensOnlyToPlay) {
			t.Errorf("%s returned %v, want %v", name, err, errOpensOnlyToPlay)
		}
	}
	if n := srv.Requests.Load(); n != 0 || p.HasPreload() {
		t.Errorf("%d requests, preload %v; want none", n, p.HasPreload())
	}
}

// A failed download says what went wrong, and nothing plays.
func TestAmbientFailuresAreReported(t *testing.T) {
	p, _, rec, _, srv := ambientPlayer(t)
	srv.Serve(func(w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, "gone", http.StatusNotFound)
		return true
	})
	err := p.PlayAt(ambient.URI(rec), 0, 0)
	if err == nil || p.IsPlaying() {
		t.Fatalf("error %v, playing %v; want a failure", err, p.IsPlaying())
	}
	if want := rec.Title + ": download failed: the server answered 404 Not Found"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q, want it to say %q", err, want)
	}
}
