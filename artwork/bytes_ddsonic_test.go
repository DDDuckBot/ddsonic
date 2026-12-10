package artwork

// ddsonic: what artwork accepts as an image, from its bytes alone,
// whichever way they came (#38, Cover Duck §12). Synthetic images only.

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// Decode takes PNG, JPEG and GIF, told apart by their bytes, not a name or
// a declared type; it refuses anything else, anything malformed, an image
// declaring sides over maxPixels before decoding it, and more than
// maxBytes before reading a header.
func TestDecodeTakesOnlyWellFormedSupportedImages(t *testing.T) {
	small := image.NewRGBA(image.Rect(0, 0, 12, 7))
	small.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var jpg, gf bytes.Buffer
	if err := jpeg.Encode(&jpg, small, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gf, small, nil); err != nil {
		t.Fatal(err)
	}
	pngData := pngBytes(t, 12, 7)
	for name, data := range map[string][]byte{"png": pngData, "jpeg": jpg.Bytes(), "gif": gf.Bytes()} {
		img, err := Decode(data)
		if err != nil || img.Bounds().Dx() != 12 || img.Bounds().Dy() != 7 {
			t.Errorf("%s: Decode = %v, %v; want 12x7", name, img, err)
		}
	}
	oversized := append(append([]byte(nil), pngData...), make([]byte, maxBytes)...)
	for name, data := range map[string][]byte{
		"empty":           nil,
		"text":            []byte("<html>not an image</html>"),
		"webp":            append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 32)...),
		"bmp":             append([]byte("BM"), make([]byte, 60)...),
		"truncated png":   pngData[:len(pngData)/2],
		"png header only": pngData[:33],
		"huge sides":      pngBytes(t, maxPixels+1, 1),
		"over maxBytes":   oversized,
	} {
		if img, err := Decode(data); err == nil {
			t.Errorf("%s: decoded %v", name, img.Bounds())
		}
	}
}

// id3WithPicture is a minimal ID3v2.3 file whose APIC front cover holds pic.
func id3WithPicture(pic []byte) []byte {
	var body bytes.Buffer
	body.WriteByte(0) // ISO-8859-1
	body.WriteString("image/png\x00")
	body.WriteByte(3) // front cover
	body.WriteByte(0) // no description
	body.Write(pic)
	var frame bytes.Buffer
	frame.WriteString("APIC")
	_ = binary.Write(&frame, binary.BigEndian, uint32(body.Len()))
	frame.Write([]byte{0, 0})
	frame.Write(body.Bytes())
	n := frame.Len()
	var f bytes.Buffer
	f.WriteString("ID3\x03\x00\x00")
	f.Write([]byte{byte(n>>21) & 0x7f, byte(n>>14) & 0x7f, byte(n>>7) & 0x7f, byte(n) & 0x7f})
	f.Write(frame.Bytes())
	f.Write(make([]byte, 64)) // stands for the audio
	return f.Bytes()
}

// A local file's embedded picture is preferred to its folder's cover file,
// but one that is not a readable image does not hide it; nor does an
// unreadable cover file hide the next one looked for.
func TestLocalUnreadablePictureFallsBack(t *testing.T) {
	load := func(t *testing.T, embedded []byte, covers map[string][]byte) (image.Image, error) {
		t.Helper()
		dir := t.TempDir()
		audio := filepath.Join(dir, "01 Track.mp3")
		if err := os.WriteFile(audio, id3WithPicture(embedded), 0o644); err != nil {
			t.Fatal(err)
		}
		for name, data := range covers {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return (&Loader{}).Load(context.Background(), Ref{Key: "audio:" + audio, Audio: audio})
	}
	for _, tc := range []struct {
		name     string
		embedded []byte
		covers   map[string][]byte
		width    int
	}{
		{"embedded first", pngBytes(t, 20, 20), map[string][]byte{"cover.png": pngBytes(t, 30, 30)}, 20},
		{"unreadable embedded", []byte("not an image"), map[string][]byte{"cover.png": pngBytes(t, 30, 30)}, 30},
		{"embedded too large to show", pngBytes(t, maxPixels+1, 1), map[string][]byte{"cover.png": pngBytes(t, 30, 30)}, 30},
		{"unreadable cover file", []byte("not an image"), map[string][]byte{"cover.png": []byte("<html>"), "folder.jpg": pngBytes(t, 40, 40)}, 40},
		{"corrupt embedded body", corruptPNG(t), map[string][]byte{"cover.png": pngBytes(t, 30, 30)}, 30},
		{"corrupt first cover file", corruptPNG(t), map[string][]byte{"cover.png": corruptPNG(t), "folder.jpg": pngBytes(t, 40, 40)}, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, err := load(t, tc.embedded, tc.covers)
			if err != nil || img.Bounds().Dx() != tc.width {
				t.Fatalf("Load = %v, %v; want %d wide", img, err, tc.width)
			}
		})
	}
}

// corruptPNG has a well-formed PNG header (an ordinary 16x16 image) but a
// damaged body: its header passes, decoding it fails.
func corruptPNG(t *testing.T) []byte {
	t.Helper()
	b := pngBytes(t, 16, 16)
	return b[:len(b)-20]
}

// A download whose header passes but whose body does not decode is an
// error and is not cached.
func TestRemoteCorruptBodyNotCached(t *testing.T) {
	body := corruptPNG(t)
	if err := header(body); err != nil {
		t.Fatalf("setup: header %v; want a passing header", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	defer srv.Close()
	l := &Loader{Dir: t.TempDir(), Client: srv.Client()}
	if _, err := l.Load(context.Background(), Ref{Key: srv.URL, URL: srv.URL}); err == nil {
		t.Error("a corrupt image loaded")
	}
	if entries, _ := os.ReadDir(l.Dir); len(entries) != 0 {
		t.Errorf("cached %v", entries)
	}
}

// A cached file whose body no longer decodes, its header intact, is
// dropped and fetched again once: a good download replaces it, and a bad
// one is an error after that one request, leaving nothing cached.
func TestCachedCorruptBodyRefetchedOnce(t *testing.T) {
	for _, tc := range []struct {
		name   string
		served []byte
		width  int // 0: an error
	}{
		{"good again", pngBytes(t, 24, 24), 24},
		{"still corrupt", corruptPNG(t), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Write(tc.served)
			}))
			defer srv.Close()
			l := &Loader{Dir: t.TempDir(), Client: srv.Client()}
			if err := os.WriteFile(l.cachePath(srv.URL), corruptPNG(t), 0o600); err != nil {
				t.Fatal(err)
			}
			img, err := l.Load(context.Background(), Ref{Key: srv.URL, URL: srv.URL})
			if n := requests.Load(); n != 1 {
				t.Errorf("requests = %d, want 1", n)
			}
			entries, _ := os.ReadDir(l.Dir)
			if tc.width == 0 {
				if err == nil || len(entries) != 0 {
					t.Errorf("Load = %v, %v; cache %v; want an error and nothing cached", img, err, entries)
				}
				return
			}
			if err != nil || img.Bounds().Dx() != tc.width || len(entries) != 1 {
				t.Fatalf("Load = %v, %v; cache %v", img, err, entries)
			}
			if _, err := l.Load(context.Background(), Ref{Key: srv.URL, URL: srv.URL}); err != nil || requests.Load() != 1 {
				t.Errorf("second load: %v after %d requests; want the cached image", err, requests.Load())
			}
		})
	}
}
