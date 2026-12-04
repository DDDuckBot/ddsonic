package ambient_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/ambient/ambienttest"
)

// setup serves the test recording and returns a store for it with an empty
// cache.
func setup(t *testing.T) (*ambient.Store, ambient.Recording, []byte, *ambienttest.Server) {
	t.Helper()
	data, rec := ambienttest.Ogg(t)
	srv := ambienttest.NewServer(t, map[string][]byte{rec.File: data})
	return &ambient.Store{Dir: filepath.Join(t.TempDir(), "sounds"), Endpoint: srv.URL}, rec, data, srv
}

// play opens the recording through the factory, as the player does.
func play(t *testing.T, s *ambient.Store, rec ambient.Recording) (frames [][2]float64, err error) {
	t.Helper()
	dec, format, dur, err := ambient.Factory(s, []ambient.Recording{rec})(context.Background(), ambient.URI(rec))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	if dur != 0 || dec.Len() != 0 || format.NumChannels != 2 {
		t.Errorf("duration %v, length %d, %d channels; want an endless stereo track", dur, dec.Len(), format.NumChannels)
	}
	buf := make([][2]float64, 1000)
	n, ok := dec.Stream(buf)
	if !ok || n != len(buf) {
		t.Fatalf("streamed %d frames (ok %v), want %d", n, ok, len(buf))
	}
	return buf, nil
}

// cacheFiles lists what is in the cache directory.
func cacheFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// The loop plays the recording's frames, and at its end its first frame
// follows its last in the same call: nothing is added, dropped or changed
// at the join, whatever size the player asks for.
func TestLoopJoinsWithoutAGap(t *testing.T) {
	s, rec, data, _ := setup(t)
	once := ambienttest.Frames(t, data)
	dec, _, _, err := ambient.Factory(s, []ambient.Recording{rec})(context.Background(), ambient.URI(rec))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()

	want := len(once)*3 + len(once)/2
	var got [][2]float64
	sizes := []int{512, 1, 4096, 333, len(once), 7}
	for i := 0; len(got) < want; i++ {
		buf := make([][2]float64, sizes[i%len(sizes)])
		n, ok := dec.Stream(buf)
		if !ok || n != len(buf) {
			t.Fatalf("call %d streamed %d of %d frames (ok %v, err %v); a loop never runs short", i, n, len(buf), ok, dec.Err())
		}
		got = append(got, buf...)
	}
	for i := range want {
		if got[i] != once[i%len(once)] {
			t.Fatalf("frame %d (pass %d, frame %d) is %v, want %v", i, i/len(once)+1, i%len(once), got[i], once[i%len(once)])
		}
	}
	if dec.Position() != len(got) {
		t.Errorf("Position %d, want the %d frames played", dec.Position(), len(got))
	}
	if err := dec.Seek(10); err != nil || dec.Position() != len(got) {
		t.Errorf("Seek moved the loop or failed: %v", err)
	}
}

// The first play downloads the recording into the cache; later plays use
// the cached file and need no network.
func TestDownloadsOnceThenPlaysOffline(t *testing.T) {
	s, rec, data, srv := setup(t)
	if _, err := play(t, s, rec); err != nil {
		t.Fatal(err)
	}
	if got := cacheFiles(t, s.Dir); !slices.Equal(got, []string{rec.File}) {
		t.Fatalf("cache holds %v, want only %s", got, rec.File)
	}
	if cached, _ := os.ReadFile(filepath.Join(s.Dir, rec.File)); string(cached) != string(data) {
		t.Fatal("cached file differs from the recording")
	}

	srv.Close()
	for range 2 {
		if _, err := play(t, s, rec); err != nil {
			t.Fatalf("offline play: %v", err)
		}
	}
	if n := srv.Requests.Load(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
}

// Nothing that is not exactly the recording is admitted to the cache or
// played: a wrong file, a short or long one, an error page, a broken
// connection. Each failure says what went wrong, leaves no file behind,
// and the next play tries again.
func TestRefusesWhatIsNotTheRecording(t *testing.T) {
	s, rec, data, srv := setup(t)
	flipped := slices.Clone(data)
	flipped[len(flipped)/2] ^= 1

	for _, c := range []struct {
		name  string
		serve func(w http.ResponseWriter)
		want  string
	}{
		{"one bit changed", func(w http.ResponseWriter) { w.Write(flipped) }, "SHA-256"},
		{"short", func(w http.ResponseWriter) { w.Write(data[:len(data)-1]) }, "bytes, not"},
		{"long", func(w http.ResponseWriter) { w.Write(append(slices.Clone(data), 0)) }, "more than"},
		{"declared wrong length", func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)-10))
			w.Write(data[:len(data)-10])
		}, "offers"},
		{"not found", func(w http.ResponseWriter) { http.Error(w, "gone", http.StatusNotFound) }, "404"},
		{"connection broken", func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data[:len(data)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // the server drops the connection
		}, "download failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv.Serve(func(w http.ResponseWriter, _ *http.Request) bool { c.serve(w); return true })
			_, err := play(t, s, rec)
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), rec.Title+": download failed") {
				t.Fatalf("error %v, want %q after %q", err, c.want, rec.Title+": download failed")
			}
			if got := cacheFiles(t, s.Dir); len(got) != 0 {
				t.Fatalf("cache holds %v after a failed download", got)
			}
		})
	}

	srv.Serve(nil)
	if _, err := play(t, s, rec); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

// A cached copy that was damaged or cut short is downloaded again.
func TestReplacesADamagedCopy(t *testing.T) {
	s, rec, data, srv := setup(t)
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Dir, rec.File)
	if err := os.WriteFile(path, data[:len(data)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := play(t, s, rec); err != nil {
		t.Fatal(err)
	}
	if cached, _ := os.ReadFile(path); string(cached) != string(data) || srv.Requests.Load() != 1 {
		t.Errorf("damaged copy not replaced (%d downloads)", srv.Requests.Load())
	}
}

// Ending the context stops a download at once, and a play waiting for it.
func TestCancelStopsTheDownload(t *testing.T) {
	s, rec, _, srv := setup(t)
	started := make(chan struct{}, 2)
	srv.Serve(func(w http.ResponseWriter, r *http.Request) bool {
		started <- struct{}{}
		<-r.Context().Done() // the client went away
		return true
	})
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.Open(ctx, rec); errs <- err }()
	}
	<-started
	cancel()
	for range 2 {
		select {
		case err := <-errs:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("error %v, want cancelled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Open did not return after its context ended")
		}
	}
	if got := cacheFiles(t, s.Dir); len(got) != 0 {
		t.Errorf("cache holds %v after a cancelled download", got)
	}
}

// Plays of one recording at the same time download it once.
func TestConcurrentPlaysDownloadOnce(t *testing.T) {
	s, rec, _, srv := setup(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := s.Open(context.Background(), rec)
			if err != nil {
				t.Error(err)
				return
			}
			f.Close()
		}()
	}
	wg.Wait()
	if n := srv.Requests.Load(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
}

// Without a place to download from, a recording that is not in the cache
// cannot play, and says so.
func TestUnavailableWithoutEndpoint(t *testing.T) {
	_, rec := ambienttest.Ogg(t)
	s := &ambient.Store{Dir: t.TempDir()}
	if _, err := s.Open(context.Background(), rec); !errors.Is(err, ambient.ErrUnavailable) {
		t.Errorf("error %v, want ErrUnavailable", err)
	}
}

// The manifest pins each recording exactly, and its IDs and files are
// distinct and safe as path parts. The twelve Blanket recordings are listed
// A–Z, with Tim Verberne's two spaceship recordings between Rain and Storm.
func TestManifest(t *testing.T) {
	if want := "https://github.com/DaphnisDuck/ddsonic/releases/download/sounds-ambient-v1"; len(ambient.Recordings) != 14 || ambient.Endpoint != want {
		t.Fatalf("%d recordings, endpoint %q; want the fourteen, at %q", len(ambient.Recordings), ambient.Endpoint, want)
	}
	var order []string
	for _, r := range ambient.Recordings {
		order = append(order, r.ID)
	}
	if want := []string{"birds", "boat", "city", "coffee-shop", "fireplace", "rain", "spaceship-1", "spaceship-2", "storm", "stream", "summer-night", "train", "waves", "wind"}; !slices.Equal(order, want) {
		t.Errorf("recordings %v, want %v", order, want)
	}
	spaceships := []ambient.Recording{
		{ID: "spaceship-1", Title: "Spaceship 1", File: "spaceship-1.ogg", Size: 1605104, SHA256: "955527bb15dde7c2d46bc81db24adbb99259d3dff0c807d63d78be5c013ba5a4", Credit: "Tim Verberne, CC0 1.0", Description: "Steady spacecraft cockpit hum"},
		{ID: "spaceship-2", Title: "Spaceship 2", File: "spaceship-2.ogg", Size: 1496836, SHA256: "0339608ffebf549bae10454dbf7c83f540670d1a8b0f849f230b7b3fd2f332fb", Credit: "Tim Verberne, CC0 1.0", Description: "Low spacecraft cockpit machinery and air rumble"},
	}
	if got := ambient.Recordings[6:8]; !slices.Equal(got, spaceships) {
		t.Errorf("spaceship recordings %+v, want %+v", got, spaceships)
	}
	for _, r := range ambient.Recordings {
		if r.Description != "" && !strings.HasPrefix(r.ID, "spaceship-") {
			t.Errorf("%s has a description, %q; only the spaceships have one", r.ID, r.Description)
		}
	}
	ids, files := map[string]bool{}, map[string]bool{}
	for _, r := range ambient.Recordings {
		if ids[r.ID] || files[r.File] || r.File != r.ID+".ogg" || filepath.Base(r.File) != r.File || r.Size <= 0 || len(r.SHA256) != 64 || r.Title == "" || r.Credit == "" {
			t.Errorf("recording %+v", r)
		}
		ids[r.ID], files[r.File] = true, true
		if got, ok := ambient.Parse(ambient.URI(r), ambient.Recordings); !ok || got != r {
			t.Errorf("Parse(URI(%s)) = %v, %v", r.ID, got, ok)
		}
	}
	if _, ok := ambient.Parse(ambient.Scheme+"nope", ambient.Recordings); ok {
		t.Error("an unknown recording parsed")
	}
}
