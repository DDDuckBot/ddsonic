package noise

import "math"

// Gray noise is shaped by the ISO 226:2003 equal-loudness contour at
// grayPhon: its power density at each frequency, relative to 1 kHz, is the
// sound pressure level the contour needs there minus grayPhon. A tone at
// any frequency on the contour sounds as loud as a 1 kHz tone at grayPhon
// dB SPL, so the noise puts more power where hearing is less sensitive.
//
// The contours change with level: quieter listening needs more low-end
// boost for the same balance, louder needs less. ddsonic cannot know the
// level a speaker or headphone plays at, so gray uses one fixed reference,
// 60 phon, a moderate listening level, where the contours are well
// established. Below about 100 Hz the contour asks for a boost that grows
// to almost +50 dB at 20 Hz; the contours are measured with pure tones, and
// that much low-frequency power would make gray a rumble and use up the
// digital headroom, so the boost is held at grayMaxBoost. Above 12.5 kHz,
// where the standard has no data, the 12.5 kHz level holds.
const (
	grayPhon     = 60.0
	grayMaxBoost = 20.0 // dB relative to 1 kHz
)

// ISO 226:2003 Table 1: the frequencies, the exponent of loudness
// perception αf, the magnitude of the linear transfer function normalized
// at 1 kHz Lu, and the threshold of hearing Tf.
var (
	isoFreq = [...]float64{20, 25, 31.5, 40, 50, 63, 80, 100, 125, 160, 200, 250, 315, 400, 500, 630, 800, 1000, 1250, 1600, 2000, 2500, 3150, 4000, 5000, 6300, 8000, 10000, 12500}
	isoAf   = [...]float64{0.532, 0.506, 0.480, 0.455, 0.432, 0.409, 0.387, 0.367, 0.349, 0.330, 0.315, 0.301, 0.288, 0.276, 0.267, 0.259, 0.253, 0.250, 0.246, 0.244, 0.243, 0.243, 0.243, 0.242, 0.242, 0.245, 0.254, 0.271, 0.301}
	isoLu   = [...]float64{-31.6, -27.2, -23.0, -19.1, -15.9, -13.0, -10.3, -8.1, -6.2, -4.5, -3.1, -2.0, -1.1, -0.4, 0.0, 0.3, 0.5, 0.0, -2.7, -4.1, -1.0, 1.7, 2.5, 1.2, -2.1, -7.1, -11.2, -10.7, -3.1}
	isoTf   = [...]float64{78.5, 68.7, 59.5, 51.1, 44.0, 37.5, 31.5, 26.5, 22.1, 17.9, 14.4, 11.4, 8.6, 6.2, 4.4, 3.0, 2.2, 2.4, 3.5, 1.7, -1.3, -4.2, -6.0, -5.4, -1.5, 6.0, 12.6, 13.9, 12.3}
)

// equalLoudness is the sound pressure level in dB at each isoFreq of the
// contour for phon (ISO 226:2003, clause 4.1).
func equalLoudness(phon float64) [len(isoFreq)]float64 {
	var lp [len(isoFreq)]float64
	for i := range isoFreq {
		af := 4.47e-3*(math.Pow(10, 0.025*phon)-1.15) +
			math.Pow(0.4*math.Pow(10, (isoTf[i]+isoLu[i])/10-9), isoAf[i])
		lp[i] = 10/isoAf[i]*math.Log10(af) - isoLu[i] + 94
	}
	return lp
}

// grayLevels is the gray shape in dB relative to 1 kHz at each isoFreq.
var grayLevels = func() [len(isoFreq)]float64 {
	lp := equalLoudness(grayPhon)
	for i := range lp {
		lp[i] = math.Min(lp[i]-grayPhon, grayMaxBoost)
	}
	return lp
}()

// grayShape is the gray power density at f relative to 1 kHz, interpolated
// linearly in dB over log frequency between the standard's frequencies.
func grayShape(f float64) float64 {
	n := len(isoFreq)
	var db float64
	switch {
	case f <= isoFreq[0]:
		db = grayLevels[0]
	case f >= isoFreq[n-1]:
		db = grayLevels[n-1]
	default:
		i := 1
		for isoFreq[i] < f {
			i++
		}
		t := math.Log(f/isoFreq[i-1]) / math.Log(isoFreq[i]/isoFreq[i-1])
		db = grayLevels[i-1] + t*(grayLevels[i]-grayLevels[i-1])
	}
	return math.Pow(10, db/10)
}
