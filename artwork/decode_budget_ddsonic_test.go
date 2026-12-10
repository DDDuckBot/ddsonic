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
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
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

// stdImageTestdata is the standard library's image test files' directory.
func stdImageTestdata(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	return filepath.Join(strings.TrimSpace(string(out)), "src", "image", "testdata")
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
	dir := stdImageTestdata(t)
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
		{"png gray", image.Config{ColorModel: color.GrayModel, Width: 100, Height: 100}, "png", false, 8 * px},
		{"png gray 16-bit", image.Config{ColorModel: color.Gray16Model, Width: 100, Height: 100}, "png", false, 16 * px},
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
	// Under the pixels, over the bytes: a plain 16-bit 4200×4200 PNG is
	// 17.6 MP, estimated about 270 MiB. It is encoded from an image drawn
	// as it is read, so the test never holds it decoded.
	b.Reset()
	if err := png.Encode(&b, plain64{image.Rect(0, 0, 4200, 4200)}); err != nil {
		t.Fatal(err)
	}
	data = b.Bytes()
	got = allocated(func() { _, err = Decode(data) })
	if !errors.Is(err, ErrUndecodable) || !strings.Contains(err.Error(), "MB to decode") {
		t.Fatalf("17.6 MP 16-bit: %v, want refused over the byte budget", err)
	}
	if got > 4<<20 {
		t.Errorf("refusing it allocated %d bytes", got)
	}
	// A plain 16-bit gray 4200×4200 PNG is counted as it would decode with
	// a tRNS chunk, 16 bytes a pixel: about 270 MiB, over the budget.
	b.Reset()
	if err := png.Encode(&b, plainGray16{image.Rect(0, 0, 4200, 4200)}); err != nil {
		t.Fatal(err)
	}
	data = b.Bytes()
	got = allocated(func() { _, err = Decode(data) })
	if !errors.Is(err, ErrUndecodable) || !strings.Contains(err.Error(), "MB to decode") {
		t.Fatalf("17.6 MP 16-bit gray: %v, want refused over the byte budget", err)
	}
	if got > 4<<20 {
		t.Errorf("refusing it allocated %d bytes", got)
	}
	if maxDecodePixels*6 > maxDecodeBytes {
		t.Errorf("a baseline colour JPEG at the pixel limit is over the byte budget")
	}
}

// A JPEG's progression is read from its frame marker; a stream it cannot
// follow counts as progressive, the costlier.
func TestJPEGProgressive(t *testing.T) {
	dir := stdImageTestdata(t)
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

// plainGray16 is a plain 16-bit gray image of r, drawn as it is read.
type plainGray16 struct{ r image.Rectangle }

func (p plainGray16) ColorModel() color.Model { return color.Gray16Model }
func (p plainGray16) Bounds() image.Rectangle { return p.r }
func (p plainGray16) At(x, y int) color.Color { return color.Gray16{0x8000} }

// plain64 is a plain opaque 16-bit image of r, drawn as it is read.
type plain64 struct{ r image.Rectangle }

func (p plain64) ColorModel() color.Model { return color.RGBA64Model }
func (p plain64) Bounds() image.Rectangle { return p.r }
func (p plain64) At(x, y int) color.Color { return color.RGBA64{0x4000, 0x8000, 0xc000, 0xffff} }

// A gray PNG's header does not say whether a tRNS chunk follows, and with
// one the decoder decodes to NRGBA (8-bit) or NRGBA64 (16-bit): the
// estimate covers that, interlaced or not, for plain gray images written
// here in the standard layout (#38).
func TestDecodeCostCoversGrayPNGWithTransparency(t *testing.T) {
	const w, h = 1024, 768
	for _, depth := range []int{8, 16} {
		for _, trns := range []bool{false, true} {
			for _, interlaced := range []bool{false, true} {
				name := fmt.Sprintf("png gray %d-bit tRNS=%v interlaced=%v", depth, trns, interlaced)
				data := grayPNG(t, w, h, depth, trns, interlaced)
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				want := map[bool]map[int]string{
					false: {8: "*image.Gray", 16: "*image.Gray16"},
					true:  {8: "*image.NRGBA", 16: "*image.NRGBA64"},
				}[trns][depth]
				if got := fmt.Sprintf("%T", img); got != want {
					t.Fatalf("%s: decoded to %s, want %s", name, got, want)
				}
				img = nil
				checkEstimate(t, name, data)
			}
		}
	}
}

// grayPNG writes a w×h gray PNG of the given bit depth (8 or 16), with a
// tRNS chunk naming one gray level transparent when trns, and Adam7
// interlaced when interlaced: a plain gradient, filter type None.
func grayPNG(t *testing.T, w, h, depth int, trns, interlaced bool) []byte {
	t.Helper()
	bpp := depth / 8
	var raw bytes.Buffer
	pass := func(x0, y0, dx, dy int) {
		for y := y0; y < h; y += dy {
			if x0 >= w {
				return
			}
			raw.WriteByte(0) // filter None
			for x := x0; x < w; x += dx {
				v := uint16((x + y) * 64)
				if bpp == 2 {
					raw.WriteByte(byte(v >> 8))
				}
				raw.WriteByte(byte(v))
			}
		}
	}
	if interlaced {
		for _, p := range [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
			pass(p[0], p[1], p[2], p[3])
		}
	} else {
		pass(0, 0, 1, 1)
	}
	var idat bytes.Buffer
	zw := zlib.NewWriter(&idat)
	if _, err := zw.Write(raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(typ string, data []byte) {
		binary.Write(&b, binary.BigEndian, uint32(len(data)))
		c := crc32.NewIEEE()
		c.Write([]byte(typ))
		c.Write(data)
		b.WriteString(typ)
		b.Write(data)
		binary.Write(&b, binary.BigEndian, c.Sum32())
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8] = byte(depth) // colour type 0 (gray), compression and filter 0
	if interlaced {
		ihdr[12] = 1
	}
	chunk("IHDR", ihdr)
	if trns {
		chunk("tRNS", []byte{0, 0}) // gray level 0 transparent
	}
	chunk("IDAT", idat.Bytes())
	chunk("IEND", nil)
	return b.Bytes()
}
