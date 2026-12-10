package artwork

// ddsonic: the decode budget (#38). Decode reads an image's header first
// and decodes it only when it is at most maxPixels a side, maxDecodePixels
// in all, and decodeCost, an upper estimate of what the standard decoder
// allocates for it, is at most maxDecodeBytes. The estimate per pixel, by
// layout, is checked against the decoders' measured allocation in
// decode_budget_ddsonic_test.go:
//
//   - JPEG: per component, 1 byte for the decoded plane and 1 for the
//     conversion a CMYK or RGB image goes through, and for a progressive
//     image 4 more, its coefficients, kept for the whole image.
//   - PNG: twice the decoded pixel's bytes (1 for paletted, 4 for colour,
//     8 for 16-bit colour): an interlaced image is decoded pass by pass,
//     then copied. A gray image counts as colour (4, or 8 for 16-bit gray):
//     the header stops before any tRNS chunk, and with one the decoder
//     decodes gray to NRGBA or NRGBA64.
//   - GIF: 2 bytes, the first frame and its working copy.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
)

const (
	// maxDecodePixels caps an image's decoded pixels: 6000×6000, beyond
	// any cover art (a Cover Art Archive original runs to a few thousand
	// a side) and far beyond the maxSide it is shown at.
	maxDecodePixels = 6000 * 6000
	// maxDecodeBytes caps decodeCost: a baseline colour JPEG at
	// maxDecodePixels fits, as does a progressive one of about 3800 a side.
	maxDecodeBytes = 256 << 20
)

// decodeCost estimates, from data's header alone, the bytes decoding it
// allocates; an error when the header does not read as a supported image.
func decodeCost(data []byte) (int64, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	return layoutCost(cfg, format, format == "jpeg" && jpegProgressive(data)), nil
}

// layoutCost is decodeCost for an image of cfg in format.
func layoutCost(cfg image.Config, format string, progressive bool) int64 {
	px := int64(cfg.Width) * int64(cfg.Height)
	var per int64
	switch format {
	case "jpeg":
		per = 2
		if progressive {
			per += 4
		}
		per *= jpegComponents(cfg.ColorModel)
	case "png":
		per = 2 * pngPixelBytes(cfg.ColorModel)
	default: // gif, the one other format registered
		per = 2
	}
	return px * per
}

// jpegComponents is the number of components of a JPEG decoded to m.
func jpegComponents(m color.Model) int64 {
	switch m {
	case color.GrayModel:
		return 1
	case color.YCbCrModel:
		return 3
	}
	return 4 // CMYK, or RGB decoded to RGBA
}

// pngPixelBytes is the most bytes per pixel a PNG whose header reads as m
// decodes to. A gray one with a tRNS chunk decodes to NRGBA (8-bit) or
// NRGBA64 (16-bit), and its header does not say whether one follows.
func pngPixelBytes(m color.Model) int64 {
	switch m {
	case color.GrayModel:
		return 4
	case color.Gray16Model, color.RGBA64Model, color.NRGBA64Model:
		return 8
	}
	if _, ok := m.(color.Palette); ok {
		return 1
	}
	return 4
}

// jpegProgressive reports whether data's frame is progressive, from its
// start-of-frame marker. A stream it cannot follow to one counts as
// progressive, the costlier.
func jpegProgressive(data []byte) bool {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return true
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xff {
			return true
		}
		m := data[i+1]
		switch {
		case m == 0xff: // fill
			i++
			continue
		case m == 0x01 || m >= 0xd0 && m <= 0xd7: // no length
			i += 2
			continue
		case m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc:
			return m == 0xc2 || m == 0xc6 || m == 0xca || m == 0xce
		}
		i += 2 + (int(data[i+2])<<8 | int(data[i+3]))
	}
	return true
}

// checkBudget refuses an image over the decode budget, from its header.
func checkBudget(data []byte, cfg image.Config) error {
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return fmt.Errorf("%w: %dx%d image is over %d pixels", ErrUndecodable, cfg.Width, cfg.Height, maxDecodePixels)
	}
	cost, err := decodeCost(data)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUndecodable, err)
	}
	if cost > maxDecodeBytes {
		return fmt.Errorf("%w: %dx%d image would take about %d MB to decode", ErrUndecodable, cfg.Width, cfg.Height, cost>>20)
	}
	return nil
}
