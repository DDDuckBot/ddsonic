package artwork

// ddsonic: the decode budget. Before an image is decoded, its header bounds
// the pixels it decodes to (maxDecodePixels) and an upper estimate of what
// decoding it allocates (decodeCost, at most maxDecodeBytes). These tests
// measure what the standard decoders actually allocate for benign images:
// the standard library's own image test files (normal pictures in every
// layout the decoders read: baseline and progressive JPEG, 4:4:4 to 4:1:0,
// gray, CMYK, RGB; PNG; GIF) and large plain images encoded here, and check
// that the estimate is never below it.

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// allocated returns the bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// decoderSlack is what a decoder allocates whatever the image's size:
// tables, buffers, readers.
const decoderSlack = 128 << 10 // measured: up to about 80 KiB, PNG's zlib

func checkEstimate(t *testing.T, name string, data []byte) {
	t.Helper()
	cost, err := decodeCost(data)
	if err != nil {
		t.Errorf("%s: decodeCost: %v", name, err)
		return
	}
	var derr error
	got := allocated(func() { _, _, derr = image.Decode(bytes.NewReader(data)) })
	if derr != nil {
		t.Errorf("%s: decode: %v", name, derr)
		return
	}
	if got > uint64(cost)+decoderSlack {
		t.Errorf("%s: decoding allocated %d bytes, estimated %d", name, got, cost)
	}
	t.Logf("%s: allocated %d, estimated %d", name, got, cost)
}

// The estimate is at or above the standard library's test images' actual
// decode allocation, each layout and progression.
func TestDecodeCostCoversStandardFixtures(t *testing.T) {
	dir := filepath.Join(runtime.GOROOT(), "src", "image", "testdata")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("the standard library's image test files: %v", err)
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		if strings.Contains(name, "truncated") || !(strings.HasSuffix(name, ".jpeg") || strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".gif")) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		checkEstimate(t, name, data)
		n++
	}
	if n < 30 {
		t.Fatalf("checked %d files, want the full set", n)
	}
}

// Large plain images: the estimate scales with the pixels as the decoders'
// allocation does.
func TestDecodeCostCoversLargeImages(t *testing.T) {
	const w, h = 2400, 2000
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	rgba64 := image.NewNRGBA64(image.Rect(0, 0, w, h))
	gray := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += 7 {
		for x := 0; x < w; x += 5 {
			rgba.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
			rgba64.Set(x, y, color.NRGBA64{uint16(x * 9), uint16(y * 11), 9000, 65535})
			gray.Set(x, y, color.Gray{uint8(x ^ y)})
		}
	}
	enc := func(f func(*bytes.Buffer) error) []byte {
		var b bytes.Buffer
		if err := f(&b); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	checkEstimate(t, "jpeg 4:2:0", enc(func(b *bytes.Buffer) error { return jpeg.Encode(b, rgba, &jpeg.Options{Quality: 85}) }))
	checkEstimate(t, "jpeg gray", enc(func(b *bytes.Buffer) error { return jpeg.Encode(b, gray, nil) }))
	checkEstimate(t, "png rgba", enc(func(b *bytes.Buffer) error { return png.Encode(b, rgba) }))
	checkEstimate(t, "png 16-bit", enc(func(b *bytes.Buffer) error { return png.Encode(b, rgba64) }))
	checkEstimate(t, "png gray", enc(func(b *bytes.Buffer) error { return png.Encode(b, gray) }))
	checkEstimate(t, "gif", enc(func(b *bytes.Buffer) error { return gif.Encode(b, rgba, &gif.Options{NumColors: 64}) }))
}

// decodeCost's estimate for each layout: per pixel, what the decoder keeps
// and what it works in.
func TestDecodeCostByLayout(t *testing.T) {
	const px = 100 * 100
	for _, tt := range []struct {
		name string
		cfg  image.Config
		fmt  string
		prog bool
		want int64
	}{
		{"jpeg baseline YCbCr", image.Config{ColorModel: color.YCbCrModel, Width: 100, Height: 100}, "jpeg", false, 6 * px},
		{"jpeg progressive YCbCr", image.Config{ColorModel: color.YCbCrModel, Width: 100, Height: 100}, "jpeg", true, 18 * px},
		{"jpeg baseline gray", image.Config{ColorModel: color.GrayModel, Width: 100, Height: 100}, "jpeg", false, 2 * px},
		{"jpeg progressive CMYK", image.Config{ColorModel: color.CMYKModel, Width: 100, Height: 100}, "jpeg", true, 24 * px},
		{"png RGBA", image.Config{ColorModel: color.RGBAModel, Width: 100, Height: 100}, "png", false, 8 * px},
		{"png NRGBA64", image.Config{ColorModel: color.NRGBA64Model, Width: 100, Height: 100}, "png", false, 16 * px},
		{"png gray", image.Config{ColorModel: color.GrayModel, Width: 100, Height: 100}, "png", false, 2 * px},
		{"gif", image.Config{ColorModel: color.Palette{color.Black}, Width: 100, Height: 100}, "gif", false, 2 * px},
	} {
		if got := layoutCost(tt.cfg, tt.fmt, tt.prog); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
}

// An image within the per-side limit but over the total pixels, or whose
// estimated decode is over the byte budget, is refused from its header:
// nothing near its decoded size is allocated.
func TestDecodeBudgetRefusesFromHeader(t *testing.T) {
	// 7000×6000 gray: each side under maxPixels, 42 MP over maxDecodePixels.
	big := image.NewGray(image.Rect(0, 0, 7000, 6000))
	var b bytes.Buffer
	if err := png.Encode(&b, big); err != nil {
		t.Fatal(err)
	}
	big = nil
	data := b.Bytes()
	var err error
	got := allocated(func() { _, err = Decode(data) })
	if !errors.Is(err, ErrUndecodable) {
		t.Fatalf("42 MP: %v, want ErrUndecodable", err)
	}
	if got > 4<<20 {
		t.Errorf("refusing it allocated %d bytes", got)
	}
	// Under the pixels, over the bytes: 5000×5000 NRGBA64 is 25 MP,
	// estimated 400 MB.
	if c := layoutCost(image.Config{ColorModel: color.NRGBA64Model, Width: 5000, Height: 5000}, "png", false); c <= maxDecodeBytes {
		t.Fatalf("estimate %d is within the budget", c)
	}
	if maxDecodePixels*6 > maxDecodeBytes {
		t.Errorf("a baseline colour JPEG at the pixel limit is over the byte budget")
	}
}

// A JPEG's progression is read from its frame marker; a stream it cannot
// follow counts as progressive, the costlier.
func TestJPEGProgressive(t *testing.T) {
	dir := filepath.Join(runtime.GOROOT(), "src", "image", "testdata")
	for name, want := range map[string]bool{
		"video-001.jpeg":                      false,
		"video-001.progressive.jpeg":          true,
		"video-001.q50.420.jpeg":              false,
		"video-001.q50.444.progressive.jpeg":  true,
		"video-005.gray.q50.progressive.jpeg": true,
	} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := jpegProgressive(data); got != want {
			t.Errorf("%s: progressive = %v, want %v", name, got, want)
		}
	}
	for _, data := range [][]byte{nil, {0xff, 0xd8}, {0xff, 0xd8, 0xff, 0xe0, 0x00}} {
		if !jpegProgressive(data) {
			t.Errorf("%x: not progressive, want the costlier", data)
		}
	}
}
