package artwork

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // decoders for the formats artwork comes in
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dhowden/tag"

	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/playlist"
)

const (
	// maxBytes caps one image file, downloaded or local; covers are tens
	// of kilobytes. Embedded pictures share the playlist cache's
	// per-picture limit.
	maxBytes = playlist.AlbumArtPictureMaxBytes
	// maxPixels caps an image's sides before it is decoded, so a small file
	// declaring a huge image cannot take gigabytes to decode.
	maxPixels = 8000
	// cacheMaxBytes caps the remote cache; the oldest files go first.
	cacheMaxBytes = 100 << 20
	// maxSide is the longest side an image is scaled down to: enough for
	// a large terminal, small enough to send quickly.
	maxSide = 512
)

// coverNames are the folder cover files looked for, in order.
var coverNames = []string{"cover", "folder", "front", "album", "albumart"}

// Loader loads artwork. Remote images are cached in Dir.
//
// With Guard set, a remote image is fetched only as Guard allows, with
// Guard's own client (Client is not used), and a URL Guard refuses is not
// read from the cache either. Without one, a Guarded Ref is refused
// (ErrRefused), from the network and the cache alike.
type Loader struct {
	Dir    string
	Client *http.Client
	Guard  *Guard
}

// Load returns r's image, scaled to at most maxSide, or ErrNone when there
// is none. A remote image comes from the cache when it is there. Every
// candidate is decoded once, by Decode.
func (l *Loader) Load(ctx context.Context, r Ref) (image.Image, error) {
	switch {
	case r.Guarded && l.Guard == nil:
		return nil, refused("a guarded image needs a guard")
	case r.URL != "":
		return l.remote(ctx, r.URL)
	case r.File != "":
		data, err := readCapped(r.File)
		if err != nil {
			return nil, err
		}
		return Decode(data)
	case r.Audio != "":
		return local(r.Audio)
	}
	return nil, ErrNone
}

// Decode decodes an image already in memory as Load decodes one it read:
// at most maxBytes and maxPixels a side, scaled to at most maxSide. It keeps
// nothing on disk.
func Decode(data []byte) (image.Image, error) {
	if err := header(data); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("artwork: decode: %w: %w", ErrUndecodable, err)
	}
	return scale(img, maxSide), nil
}

// header checks data as Decode does before decoding it, from its header
// alone: at most maxBytes, an image in a format registered here (PNG, JPEG,
// GIF), at most maxPixels a side, and within the decode budget
// (checkBudget). Every refusal is ErrUndecodable.
func header(data []byte) error {
	if len(data) > maxBytes {
		return fmt.Errorf("artwork: %w: image over %d MB", ErrUndecodable, maxBytes>>20)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("artwork: decode: %w: %w", ErrUndecodable, err)
	}
	if cfg.Width > maxPixels || cfg.Height > maxPixels {
		return fmt.Errorf("artwork: %w: %dx%d image is too large", ErrUndecodable, cfg.Width, cfg.Height)
	}
	if err := checkBudget(data, cfg); err != nil {
		return fmt.Errorf("artwork: %w", err)
	}
	return nil
}

// readCapped reads a regular file (a symlink to one included) of at most
// maxBytes. Anything else, a FIFO say, is refused rather than opened.
func readCapped(path string) ([]byte, error) {
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("artwork: %s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("artwork: %s: over %d MB", path, maxBytes>>20)
	}
	return data, nil
}

// cachePath is where the remote image at rawURL is cached.
func (l *Loader) cachePath(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(l.Dir, hex.EncodeToString(sum[:]))
}

// remote returns the image at rawURL, decoded: from the cache when the
// cached copy decodes, else downloaded once. A cached copy that does not
// decode is dropped first; a download is cached only once it has decoded.
func (l *Loader) remote(ctx context.Context, rawURL string) (image.Image, error) {
	if l.Guard != nil {
		if err := l.Guard.checkRaw(rawURL); err != nil {
			return nil, err
		}
	}
	path := l.cachePath(rawURL)
	if l.Dir != "" {
		if data, err := readCapped(path); err == nil {
			if img, err := Decode(data); err == nil {
				now := time.Now()
				_ = os.Chtimes(path, now, now) // recently used: trimmed last
				return img, nil
			}
			_ = os.Remove(path) // damaged on disk: fetched again, once
		}
	}
	data, err := l.fetch(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	img, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("artwork: fetch: %w", err) // not cached: it would never show
	}
	if l.Dir != "" && os.MkdirAll(l.Dir, 0o700) == nil && fileutil.WriteFileAtomic(path, data, 0o600) == nil {
		trim(l.Dir, cacheMaxBytes)
	}
	return img, nil
}

// fetch downloads at most maxBytes from rawURL; remote decodes it.
func (l *Loader) fetch(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("artwork: %w", err)
	}
	client := l.Client
	if l.Guard != nil {
		client = l.Guard.httpClient()
	} else if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("artwork: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artwork: fetch: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("artwork: fetch: %w", err)
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("artwork: fetch: over %d MB", maxBytes>>20)
	}
	return data, nil
}

// NoDowngrade is an http.Client CheckRedirect that refuses a redirect to
// plain http once any hop of the chain was https.
func NoDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("artwork: too many redirects")
	}
	if downgrades(req, via) {
		return fmt.Errorf("artwork: redirect from https to %s refused", req.URL.Scheme)
	}
	return nil
}

// downgrades reports whether redirecting to req, after via, leaves https:
// req is not https and some earlier hop was.
func downgrades(req *http.Request, via []*http.Request) bool {
	if req.URL.Scheme == "https" {
		return false
	}
	for _, r := range via {
		if r.URL.Scheme == "https" {
			return true
		}
	}
	return false
}

// local returns an audio file's embedded picture, else its folder's first
// cover file, decoded, else ErrNone. A picture or file that does not decode
// (Decode) is passed over for the next.
func local(audio string) (image.Image, error) {
	if info, err := os.Stat(audio); err != nil || !info.Mode().IsRegular() {
		return nil, ErrNone
	}
	if f, err := os.Open(audio); err == nil {
		m, err := tag.ReadFrom(f)
		f.Close()
		if err == nil && m.Picture() != nil {
			if img, err := Decode(m.Picture().Data); err == nil {
				return img, nil
			}
		}
	}
	entries, err := os.ReadDir(filepath.Dir(audio))
	if err != nil {
		return nil, ErrNone
	}
	for _, want := range coverNames {
		for _, e := range entries {
			name := strings.ToLower(e.Name())
			ext := filepath.Ext(name)
			if strings.TrimSuffix(name, ext) == want && slices.Contains([]string{".jpg", ".jpeg", ".png"}, ext) {
				if data, err := readCapped(filepath.Join(filepath.Dir(audio), e.Name())); err == nil {
					if img, err := Decode(data); err == nil {
						return img, nil // a symlinked cover too; a directory so named is skipped
					}
				}
			}
		}
	}
	return nil, ErrNone
}

// trim removes the oldest files in dir until it holds at most max bytes.
func trim(dir string, max int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, file{filepath.Join(dir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	slices.SortFunc(files, func(a, b file) int { return a.mod.Compare(b.mod) })
	for _, f := range files {
		if total <= max {
			return
		}
		if err := os.Remove(f.path); err == nil || errors.Is(err, fs.ErrNotExist) {
			total -= f.size
		}
	}
}
