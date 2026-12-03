// Package ambienttest gives tests an ambient recording to download and
// play, without an audio file in the repository: a stereo Ogg Vorbis test
// file (1.6 s at 44.1 kHz, chosen for its end) that
// github.com/jfreymuth/oggvorbis, the decoder's own module, ships.
package ambienttest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jfreymuth/oggvorbis"

	"github.com/bjarneo/cliamp/internal/ambient"
)

// Ogg is the test file's bytes, and a recording that is exactly that file.
func Ogg(t testing.TB) ([]byte, ambient.Recording) {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/jfreymuth/oggvorbis").Output()
	if err != nil {
		t.Fatalf("locate the oggvorbis module: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "testdata", "eof_issue.ogg"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return data, ambient.Recording{ID: "test", Title: "Test Sound", File: "test.ogg", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

// Frames is data decoded in one pass by the decoder itself, without the
// player: what one play of the recording must sound like.
func Frames(t testing.TB, data []byte) [][2]float64 {
	t.Helper()
	pcm, format, err := oggvorbis.ReadAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if format.Channels != 2 {
		t.Fatalf("fixture has %d channels, want 2", format.Channels)
	}
	frames := make([][2]float64, len(pcm)/2)
	for i := range frames {
		frames[i] = [2]float64{float64(pcm[2*i]), float64(pcm[2*i+1])}
	}
	return frames
}

// Server serves files by name, counting the requests. Serve is called for
// each request and may answer itself; when it returns false, the file is
// served as it is.
type Server struct {
	*httptest.Server
	Requests atomic.Int32

	mu    sync.Mutex
	files map[string][]byte
	serve func(w http.ResponseWriter, r *http.Request) bool
}

// NewServer serves files until the test ends.
func NewServer(t testing.TB, files map[string][]byte) *Server {
	s := &Server{files: files}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Requests.Add(1)
		s.mu.Lock()
		serve := s.serve
		data, ok := s.files[strings.TrimPrefix(r.URL.Path, "/")]
		s.mu.Unlock()
		if serve != nil && serve(w, r) {
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(s.Close)
	return s
}

// Serve sets how requests are answered from now on.
func (s *Server) Serve(f func(w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	s.serve = f
	s.mu.Unlock()
}
