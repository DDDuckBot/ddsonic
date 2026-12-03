package ambient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/bjarneo/cliamp/internal/fileutil"
)

// downloadTimeout bounds one recording's download. The largest is about
// 5 MB: two minutes at 40 kB/s.
const downloadTimeout = 2 * time.Minute

// ErrUnavailable is why a recording that is not in the cache cannot play
// while there is no Endpoint to download it from.
var ErrUnavailable = errors.New("ambient recordings cannot be downloaded yet")

// Store keeps recordings in Dir, each downloaded from Endpoint the first
// time it is played and played from Dir after that. A file is admitted to
// Dir only whole and verified, and checked again each time it is opened.
type Store struct {
	Dir      string
	Endpoint string
	Client   *http.Client // nil: http.DefaultClient

	mu    sync.Mutex
	locks map[string]chan struct{} // by File: one download of a file at a time
}

// Open returns r's file from the cache, opened and verified, downloading it
// first when the cache has no good copy. ctx ends the wait and the download.
func (s *Store) Open(ctx context.Context, r Recording) (*os.File, error) {
	release, err := s.lock(ctx, r.File)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", r.Title, err)
	}
	defer release()

	if s.Dir == "" {
		return nil, fmt.Errorf("%s: there is no cache directory to keep it in", r.Title)
	}
	path := filepath.Join(s.Dir, r.File)
	if f, err := openVerified(path, r); err == nil {
		return f, nil
	}
	if s.Endpoint == "" {
		return nil, fmt.Errorf("%s: %w", r.Title, ErrUnavailable)
	}
	data, err := s.download(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("%s: download failed: %w", r.Title, err)
	}
	if err := fileutil.WriteFileAtomic(path, data, 0o600); err != nil {
		return nil, fmt.Errorf("%s: cannot keep the download: %w", r.Title, err)
	}
	f, err := openVerified(path, r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", r.Title, err)
	}
	return f, nil
}

// lock waits, until ctx ends, for no other Open of file to be running.
func (s *Store) lock(ctx context.Context, file string) (release func(), err error) {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = make(map[string]chan struct{})
	}
	ch, ok := s.locks[file]
	if !ok {
		ch = make(chan struct{}, 1)
		s.locks[file] = ch
	}
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// download fetches r whole, and only if it is exactly r's file.
func (s *Store) download(ctx context.Context, r Recording) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Endpoint+"/"+url.PathEscape(r.File), nil)
	if err != nil {
		return nil, err
	}
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", resp.Status)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != r.Size {
		return nil, fmt.Errorf("the server offers %d bytes, not %d", resp.ContentLength, r.Size)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, r.Size+1))
	if err != nil {
		return nil, err
	}
	if err := verify(bytes.NewReader(data), r); err != nil {
		return nil, err
	}
	return data, nil
}

// openVerified opens path when it is r's file, exactly.
func openVerified(path string, r Recording) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if err := verify(f, r); err != nil {
		f.Close()
		return nil, fmt.Errorf("the copy in the cache is damaged: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// verify reads rd to its end, or just past r.Size, and reports whether it
// was r's file: r.Size bytes with r.SHA256.
func verify(rd io.Reader, r Recording) error {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(rd, r.Size+1))
	if err != nil {
		return err
	}
	if n != r.Size {
		if n > r.Size {
			return fmt.Errorf("more than %d bytes", r.Size)
		}
		return fmt.Errorf("%d bytes, not %d", n, r.Size)
	}
	if hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		return errors.New("the SHA-256 does not match")
	}
	return nil
}
