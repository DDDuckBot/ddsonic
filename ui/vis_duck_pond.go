package ui

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Duck Pond: a mallard riding a pond, drawn as half-block pixels in fixed
// truecolor. The surface rolls with the music: the low bands raise long swells
// the duck bobs on, the middle bands add a faster ripple, and the high bands
// glint on the crests. Quiet passages are calm and silence settles the water
// flat and still, so a paused pond freezes at rest.
//
// The palette is fixed RGB rather than theme colours: the drake's colours are
// what make him a mallard. Bubble Tea's renderer parses these escapes into
// cells and downsamples them for 256- and 16-colour terminals, the same as any
// lipgloss colour, so nothing here depends on the detected profile. Open sky is
// left on the terminal's own background.
//
// A pixel is half a cell: the panel is Cols pixels across and twice Rows down.
// There are three hand-drawn birds, each sized for a panel height, so a short
// panel gets a bird designed for it rather than a crop of a large one.

const (
	// The band level at which the water starts to move, and the further span
	// over which it reaches full motion. Bands read 0..1 on a dB scale; real
	// music rests well above zero, so the floor keeps quiet passages calm.
	duckPondActivityFloor = 0.25
	duckPondActivitySpan  = 0.6

	// Envelope time constants in seconds: one attack, a release per layer.
	duckPondAttack       = 0.12
	duckPondSwellRelease = 0.9
	duckPondRipRelease   = 0.5
	duckPondGlintRelease = 0.25
	// An envelope below this is rest; snapping it to zero is what lets a
	// paused pond report itself settled.
	duckPondRest = 0.003

	// The longest step the animation clock takes, so a stalled frame or a
	// long gap does not jump the waves.
	duckPondMaxStep = 0.1

	// Eyes close for the last blinkLength seconds of every blinkPeriod, only
	// while playing, so a paused pond holds still and playback never opens on
	// a blink.
	duckPondBlinkPeriod = 6.7
	duckPondBlinkLength = 0.14
)

// Palette entries. Zero is open sky and is never painted.
const (
	dpSky uint8 = iota
	dpOutline
	dpHeadDark
	dpHead
	dpHeadSheen
	dpEye
	dpEyeShine
	dpBill
	dpBillShade
	dpRing
	dpChest
	dpChestLight
	dpFlank
	dpFlankShade
	dpWing
	dpSpeculum
	dpTailBlack
	dpTailWhite
	dpStem
	dpStemDark
	dpCattail
	dpCattailLight
	dpFoam
	dpSurface
	dpWater1
	dpWater2
	dpWater3
	dpWater4
	dpWater5
	dpPaletteSize
)

var duckPondRGB = [dpPaletteSize][3]uint8{
	dpOutline:      {0x1a, 0x1d, 0x1b},
	dpHeadDark:     {0x0c, 0x4f, 0x27},
	dpHead:         {0x17, 0x7f, 0x38},
	dpHeadSheen:    {0x4c, 0xc4, 0x5a},
	dpEye:          {0x08, 0x08, 0x08},
	dpEyeShine:     {0xf0, 0xf0, 0xea},
	dpBill:         {0xec, 0xbc, 0x27},
	dpBillShade:    {0xb4, 0x84, 0x14},
	dpRing:         {0xf4, 0xf4, 0xee},
	dpChest:        {0x6c, 0x34, 0x1c},
	dpChestLight:   {0x9a, 0x50, 0x2a},
	dpFlank:        {0xc2, 0xc5, 0xc8},
	dpFlankShade:   {0x92, 0x96, 0x9b},
	dpWing:         {0x62, 0x5d, 0x57},
	dpSpeculum:     {0x3a, 0x5c, 0xd4},
	dpTailBlack:    {0x12, 0x12, 0x14},
	dpTailWhite:    {0xe6, 0xe6, 0xe1},
	dpStem:         {0x5b, 0x93, 0x30},
	dpStemDark:     {0x3a, 0x6a, 0x22},
	dpCattail:      {0x6a, 0x3a, 0x1c},
	dpCattailLight: {0x8c, 0x55, 0x2e},
	dpFoam:         {0xe8, 0xf8, 0xfc},
	dpSurface:      {0x7c, 0xd6, 0xea},
	dpWater1:       {0x36, 0xa6, 0xd2},
	dpWater2:       {0x24, 0x84, 0xbc},
	dpWater3:       {0x1a, 0x68, 0xa2},
	dpWater4:       {0x13, 0x50, 0x86},
	dpWater5:       {0x0e, 0x3b, 0x68},
}

// Sprite letters, one per pixel; '.' is transparent.
var duckPondLetters = map[byte]uint8{
	'K': dpOutline,
	'G': dpHeadDark,
	'H': dpHead,
	'h': dpHeadSheen,
	'E': dpEye,
	'e': dpEyeShine,
	'Y': dpBill,
	'y': dpBillShade,
	'W': dpRing,
	'C': dpChest,
	'c': dpChestLight,
	'L': dpFlank,
	'M': dpFlankShade,
	'D': dpWing,
	'S': dpSpeculum,
	'T': dpTailBlack,
	'w': dpTailWhite,
}

// The birds face left. Each has rows below its waterline that the water
// covers; a bob that lifts him shows the top of them, as a real hull would.

// duckPondTiny is for panels of three to six rows.
var duckPondTinyArt = []string{
	"..hHG.......",
	".hEHHG......",
	"YYHHGG....T.",
	".yWWW....TT.",
	".cCCMDDSSDLw",
	".cCLLLLLLLL.",
	".CCMMMMMMMM.",
}

// duckPondCompact is drawn for the default seven-row panel: nine pixels above
// the water and one below. At this size an outline would cost a fifth of the
// bird, so shaded edges stand in for it.
var duckPondCompactArt = []string{
	"....hHHG............",
	"...hhHHHG...........",
	"..hHEHHHGG..........",
	"YYYHHHHHGG..........",
	".yyyGHHGG.........T.",
	"....WWWW.........TT.",
	"...cCCCCMMDDDDDDDTTw",
	"..cCCCCMLLDDSSWDDLww",
	"..cCCCLLLLLLLLLLLLL.",
	"...CCMMMMMMMMMMMMM..",
}

// duckPondLarge is the owner-approved prototype bird, recoloured.
var duckPondLargeArt = []string{
	"..........KKKKK.....................",
	"........KKhhhHHKK...................",
	".......KhhhhHHHHHK..................",
	"......KhhHeEHHHHHHK.................",
	"......KhHHEEHHHHHHK.................",
	"..KKKKKHHHHHHHGGGGK.................",
	".KYYYYYKHHHHHHGGGGK.................",
	"KYYYYYYYKHHHHHGGGK..................",
	".KKyyyyyKHHHHHGGK...................",
	"...KKKKK.KHHHGGK...............T....",
	".........KWWWWWK...............TT...",
	"........KccccccCKKKKKKKKKKKKKKKKwK..",
	"......KccccCCCCWWLLLLLLLLLLLLKKwwK..",
	".....KcccccCCCCDDDDDDDDDDDDDDDKKKK..",
	".....KccccCCCCDDDWSSSSSWDDDDDDLLK...",
	".....KcccCCCCLDDDDDDDDDDDDDDDLLLK...",
	"......KcCCCLLLLLDDDDDDDDDDDLLLLLK...",
	".......KCCLLLLLLLLLLLLLLLLLLLLLK....",
	"........KKMMMMMMMMMMMMMMMMMMMMKK....",
	"..........KKKKKKKKKKKKKKKKKKKKKK....",
}

// duckPondSprite is a bird decoded to palette indices.
type duckPondSprite struct {
	w, h int
	// Rows above the bird's own waterline.
	above int
	// The widest stretch of hull on the waterline row, for the wake.
	hullL, hullR int
	// How far the bird may bob each way, in its own pixels.
	bob int
	px  []uint8
}

func newDuckPondSprite(art []string, submerged, bob int) duckPondSprite {
	s := duckPondSprite{h: len(art), above: len(art) - submerged, bob: bob}
	for _, row := range art {
		s.w = max(s.w, len(row))
	}
	s.px = make([]uint8, s.w*s.h)
	for y, row := range art {
		for x := range len(row) {
			s.px[y*s.w+x] = duckPondLetters[row[x]]
		}
	}
	wl := art[s.above-1]
	s.hullL = len(wl) - len(strings.TrimLeft(wl, "."))
	s.hullR = len(strings.TrimRight(wl, ".")) - 1
	return s
}

var duckPondSprites = []duckPondSprite{
	newDuckPondSprite(duckPondTinyArt, 1, 1),
	newDuckPondSprite(duckPondCompactArt, 1, 1),
	newDuckPondSprite(duckPondLargeArt, 3, 1),
}

// duckPondFrameLayout places the bird and the water for one panel size.
type duckPondFrameLayout struct {
	cols, pixRows int
	sprite        *duckPondSprite
	scale         int
	// First pixel row of water at rest.
	waterline int
	// Left pixel column of the bird.
	left int
	// Vertical extent of a wave and of the bob, in pixels.
	amp   float64
	bobPx int
}

// duckPondLayout picks the largest bird that fits with room to bob above and
// a band of water below, and puts the waterline where that bird looks settled.
// A panel too small for every bird still gets the smallest; Render then
// lowers him so his head stays in view.
func duckPondLayout(cols, pixRows int) duckPondFrameLayout {
	l := duckPondFrameLayout{cols: cols, pixRows: pixRows, sprite: &duckPondSprites[0], scale: 1}
	minWater := max(2, int(math.Round(float64(pixRows)*0.25)))
	fits := func(s *duckPondSprite, scale int) bool {
		need := (s.above + s.bob) * scale
		return need <= pixRows-minWater && s.w*scale+4 <= cols
	}
	for i := len(duckPondSprites) - 1; i >= 0; i-- {
		s := &duckPondSprites[i]
		if i == len(duckPondSprites)-1 && fits(s, 2) {
			l.sprite, l.scale = s, 2
			break
		}
		if fits(s, 1) {
			l.sprite = s
			break
		}
	}
	s := l.sprite
	l.bobPx = s.bob * l.scale
	top := s.above*l.scale + l.bobPx
	l.waterline = min(max(int(math.Round(float64(pixRows)*0.64)), top), pixRows-2)
	if l.waterline < 1 {
		l.waterline = pixRows - 1
	}
	l.left = (cols - s.w*l.scale) / 2
	l.amp = min(3, max(0.7, float64(pixRows)/14))
	return l
}

type duckPondDriver struct {
	// Seconds of animation, advanced from the tick clock.
	t       float64
	lastNow time.Time
	playing bool

	swell, rip, glint float64

	pix     []uint8
	shade   []uint8 // per cell: 0 none, else a water texture glyph index
	surface []int   // first water pixel row per column
	sb      strings.Builder
}

func newDuckPondDriver() visModeDriver { return &duckPondDriver{} }

func (*duckPondDriver) AnalysisSpec(*Visualizer) VisAnalysisSpec {
	return spectrumAnalysisSpec(DefaultSpectrumBands)
}

func (*duckPondDriver) TickInterval(_ *Visualizer, ctx VisTickContext) time.Duration {
	return defaultDriverTickInterval(ctx)
}

func (d *duckPondDriver) OnEnter(*Visualizer) { d.reset() }

func (*duckPondDriver) OnLeave(*Visualizer) {}

func (d *duckPondDriver) reset() {
	d.t = 0
	d.lastNow = time.Time{}
	d.playing = false
	d.swell, d.rip, d.glint = 0, 0, 0
}

func (d *duckPondDriver) pauseSettled() bool {
	return d.swell == 0 && d.rip == 0 && d.glint == 0
}

func (d *duckPondDriver) Tick(v *Visualizer, ctx VisTickContext) {
	defaultDriverTick(v, ctx, d.AnalysisSpec(v))
	if ctx.OverlayActive {
		d.lastNow = time.Time{}
		return
	}
	dt := TickFast.Seconds()
	if !ctx.Now.IsZero() {
		if !d.lastNow.IsZero() {
			dt = min(duckPondMaxStep, max(0, ctx.Now.Sub(d.lastNow).Seconds()))
		}
		d.lastNow = ctx.Now
	}
	d.playing = ctx.Playing
	d.advance(v.SmoothedBands(), dt)
}

// duckPondActivity maps a band level to how hard the water moves.
func duckPondActivity(level float64) float64 {
	return min(1, max(0, (level-duckPondActivityFloor)/duckPondActivitySpan))
}

func duckPondEase(v, target, dt, release float64) float64 {
	tau := release
	if target > v {
		tau = duckPondAttack
	}
	v += (target - v) * (1 - math.Exp(-dt/tau))
	if v < duckPondRest {
		return 0
	}
	return v
}

func (d *duckPondDriver) advance(bands []float64, dt float64) {
	d.t += dt
	n := len(bands)
	var low, mid, high float64
	if n > 0 {
		low = bandAvg(bands, 0, max(1, n*3/10))
		mid = bandAvg(bands, n*3/10, n*7/10)
		// The top band is empty on most material (encoders cut above 16 kHz),
		// so the louder of the high bands stands for them.
		for i := n * 7 / 10; i < n; i++ {
			high = max(high, bands[i])
		}
	}
	d.swell = duckPondEase(d.swell, duckPondActivity(low), dt, duckPondSwellRelease)
	d.rip = duckPondEase(d.rip, duckPondActivity(mid), dt, duckPondRipRelease)
	d.glint = duckPondEase(d.glint, duckPondActivity(high), dt, duckPondGlintRelease)
}

// waveAt is the surface displacement at column x, in pixels, positive down.
func (d *duckPondDriver) waveAt(x, amp float64) float64 {
	t := d.t
	h := d.swell * 1.3 * amp * (0.7*math.Sin(0.16*x-1.7*t) + 0.3*math.Sin(0.07*x+0.9*t+1))
	h += d.rip * 0.6 * amp * math.Sin(0.55*x-3.1*t) * (0.6 + 0.4*math.Sin(0.09*x+0.5*t))
	return h
}

func duckPondHash(x, y, z int) float64 {
	h := uint32(0x9E3779B1)
	for _, v := range [3]int{x, y, z} {
		h ^= uint32(v)
		h *= 0x85EBCA6B
		h ^= h >> 13
		h *= 0xC2B2AE35
		h ^= h >> 16
	}
	return float64(h) / 4294967296.0
}

func (d *duckPondDriver) Render(v *Visualizer) string {
	cols, rows := PanelWidth, v.Rows
	if cols <= 0 || rows <= 0 {
		return ""
	}
	pixRows := rows * 2
	l := duckPondLayout(cols, pixRows)
	if n := cols * pixRows; cap(d.pix) < n {
		d.pix = make([]uint8, n)
		d.shade = make([]uint8, cols*rows)
	} else {
		d.pix = d.pix[:n]
		d.shade = d.shade[:cols*rows]
		clear(d.pix)
		clear(d.shade)
	}
	if cap(d.surface) < cols {
		d.surface = make([]int, cols)
	}
	d.surface = d.surface[:cols]

	s := l.sprite
	sc := l.scale
	// The bird rides the mean surface under his middle.
	mid := float64(l.left + s.w*sc/2)
	bob := 0.0
	for k := -4; k <= 4; k++ {
		bob += d.waveAt(mid+float64(k*sc), l.amp)
	}
	bobPx := min(l.bobPx, max(-l.bobPx, int(math.Round(bob/9))))
	// A panel too short for the bird keeps his head in view: he sits lower
	// and stands in front of the water instead of losing his crown.
	duckWL := max(l.waterline+bobPx, s.above*sc)
	hullL, hullR := l.left+s.hullL*sc, l.left+(s.hullR+1)*sc-1

	for x := range cols {
		top := l.waterline + int(math.Round(d.waveAt(float64(x), l.amp)))
		if x >= hullL && x <= hullR {
			top = duckWL // the hull holds the water flat beneath it
		}
		d.surface[x] = min(pixRows, max(0, top))
	}

	d.drawCattails(l)
	d.drawDuck(l, duckWL)
	d.drawWater(l, duckWL, hullL, hullR)
	return d.compose(cols, rows)
}

func (d *duckPondDriver) drawDuck(l duckPondFrameLayout, duckWL int) {
	s := l.sprite
	sc := l.scale
	top := duckWL - s.above*sc
	blink := d.playing && math.Mod(d.t, duckPondBlinkPeriod) >= duckPondBlinkPeriod-duckPondBlinkLength
	for sy := range s.h {
		for sx := range s.w {
			c := s.px[sy*s.w+sx]
			if c == dpSky {
				continue
			}
			if blink && (c == dpEye || c == dpEyeShine) {
				c = dpHead
			}
			for dy := range sc {
				py := top + sy*sc + dy
				if py < 0 || py >= l.pixRows {
					continue
				}
				for dx := range sc {
					px := l.left + sx*sc + dx
					if px >= 0 && px < l.cols {
						d.pix[py*l.cols+px] = c
					}
				}
			}
		}
	}
}

// drawCattails stands a clump of reeds near each edge when the panel has room
// beside the bird for them. They are drawn first; the bird and water cover them.
func (d *duckPondDriver) drawCattails(l duckPondFrameLayout) {
	sky := l.waterline
	if sky < 5 {
		return
	}
	reach := l.sprite.w * l.scale
	const gap = 3
	type stem struct {
		dx     int
		height float64
	}
	// Offsets from the panel edge, mirrored on the right.
	left := [...]stem{{2, 0.9}, {4, 0.62}, {5, 0.78}}
	right := [...]stem{{3, 0.72}, {5, 0.95}, {6, 0.56}}
	for side := range 2 {
		set := left
		if side == 1 {
			set = right
		}
		for _, st := range set {
			x := st.dx
			if side == 1 {
				x = l.cols - 1 - st.dx
			}
			if x < 0 || x >= l.cols || (x >= l.left-gap && x < l.left+reach+gap) {
				continue
			}
			h := int(math.Round(float64(sky) * st.height))
			if h < 4 {
				continue
			}
			base := d.surface[x]
			headLen := min(4*l.scale, max(2, int(math.Round(float64(h)*0.22))))
			for k := range h + l.pixRows {
				py := base - h + k
				if py < 0 || py >= l.pixRows {
					continue
				}
				c := dpStem
				switch {
				case k == 0:
					c = dpStemDark // the spike above the head
				case k <= headLen:
					c = dpCattail
					if k == 1 {
						c = dpCattailLight
					}
				case (x+k)%3 == 0:
					c = dpStemDark
				}
				for w := range l.scale {
					if xx := x + w*(1-2*side); xx >= 0 && xx < l.cols {
						d.pix[py*l.cols+xx] = c
					}
				}
			}
		}
	}
}

func (d *duckPondDriver) drawWater(l duckPondFrameLayout, duckWL, hullL, hullR int) {
	cols, pixRows := l.cols, l.pixRows
	depthSpan := max(1, pixRows-l.waterline)
	glintStep := int(d.t * 8)
	energetic := d.swell+d.rip > 0.5
	for x := range cols {
		first := d.surface[x]
		underHull := x >= hullL && x <= hullR
		wake := (x >= hullL-2*l.scale && x < hullL+l.scale) || (x > hullR-l.scale && x <= hullR+2*l.scale)
		slope := 0.0
		if x > 0 && x < cols-1 {
			slope = float64(d.surface[x+1] - d.surface[x-1])
		}
		for py := first; py < pixRows; py++ {
			i := py*cols + x
			if d.pix[i] != dpSky && py < duckWL && d.pix[i] < dpStem {
				continue // the bird sits on the water, not in it
			}
			depth := py - first
			var c uint8
			switch {
			case depth == 0:
				c = dpSurface
				if wake && d.swell+d.rip > 0.05 {
					c = dpFoam
				}
				if energetic && slope < 0 && !underHull {
					c = dpFoam
				}
				if d.glint > 0.04 && duckPondHash(x, glintStep, 3) < d.glint*0.16 {
					c = dpFoam
				}
			case depth == 1:
				c = dpWater1
			default:
				// Four tones darkening with depth, spread over the water below
				// the surface layers; shallow water steps no faster than four
				// pixels per tone, so a short panel keeps its lighter blues.
				below := py - l.waterline - 2
				c = dpWater2 + uint8(min(3, max(0, below*4/max(4, depthSpan-2))))
			}
			d.pix[i] = c
		}
	}
	// Texture the cells that lie wholly in deep water.
	t := d.t
	for row := range len(d.shade) / cols {
		a, b := row*2, row*2+1
		for x := range cols {
			ca, cb := d.pix[a*cols+x], d.pix[b*cols+x]
			if ca < dpWater2 || cb < dpWater2 || a-d.surface[x] < 2 {
				continue
			}
			p := 0.5*float64(x) + 1.3*float64(a-d.surface[x])/2
			k := min(1, d.rip*4)
			v := 0.25*math.Sin(p)*(1-k) + (0.25+d.rip)*math.Sin(p-3.1*t)*k
			v += 0.35 * math.Sin(0.11*float64(x)-0.8*t+0.3*float64(a)) * d.swell
			dens := v + 0.3 + 0.35*(d.swell+d.rip)/2
			switch {
			case dens > 0.7:
				d.shade[row*cols+x] = 2
			case dens > 0.35:
				d.shade[row*cols+x] = 1
			}
		}
	}
}

var duckPondShades = [...]string{"", "░", "▒"}

// Cached SGR parameter strings per palette entry.
var duckPondFG, duckPondBG [dpPaletteSize]string

func init() {
	for i, c := range duckPondRGB {
		rgb := strconv.Itoa(int(c[0])) + ";" + strconv.Itoa(int(c[1])) + ";" + strconv.Itoa(int(c[2]))
		duckPondFG[i] = "38;2;" + rgb
		duckPondBG[i] = "48;2;" + rgb
	}
	duckPondBG[dpSky] = "49"
	duckPondFG[dpSky] = "39"
}

// compose flattens pixel pairs into half-block cells. A solid cell is a full
// block so the bird keeps its shape where colour is stripped; open sky is a
// plain space on the terminal background.
func (d *duckPondDriver) compose(cols, rows int) string {
	sb := &d.sb
	sb.Reset()
	sb.Grow(rows * cols * 8)
	for row := range rows {
		if row > 0 {
			sb.WriteByte('\n')
		}
		fg, bg := -1, -1
		set := func(f, b int) {
			if f == fg && b == bg {
				return
			}
			sb.WriteString("\x1b[")
			switch {
			case f != fg && b != bg:
				sb.WriteString(duckPondFG[f])
				sb.WriteByte(';')
				sb.WriteString(duckPondBG[b])
			case f != fg:
				sb.WriteString(duckPondFG[f])
			default:
				sb.WriteString(duckPondBG[b])
			}
			sb.WriteByte('m')
			fg, bg = f, b
		}
		for x := range cols {
			a := int(d.pix[(row*2)*cols+x])
			b := int(d.pix[(row*2+1)*cols+x])
			switch sh := d.shade[row*cols+x]; {
			case sh != 0:
				// A lighter water tone flecked over the cell's own depth.
				set(min(a, b)-1, max(a, b))
				sb.WriteString(duckPondShades[sh])
			case a == int(dpSky) && b == int(dpSky):
				if bg != int(dpSky) {
					set(max(fg, 0), int(dpSky))
				}
				sb.WriteByte(' ')
			case a == b:
				if isDuckPondWater(a) {
					if bg != a {
						set(max(fg, 0), a)
					}
					sb.WriteByte(' ')
				} else {
					set(a, max(bg, 0))
					sb.WriteString("█")
				}
			case a == int(dpSky):
				set(b, int(dpSky))
				sb.WriteString("▄")
			default:
				set(a, b)
				sb.WriteString("▀")
			}
		}
		sb.WriteString("\x1b[0m")
	}
	return sb.String()
}

func isDuckPondWater(c int) bool { return c >= int(dpSurface) }
