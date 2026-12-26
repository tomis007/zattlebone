// Package render draws the battlefield and its screens into a paletted framebuffer.
package render

import (
	"math"
	"slices"
	"strings"
)

// Hues. Each has `Levels` brightness steps, the two darkest for faces only. With
// black that makes 16 colours, by palette index.
const (
	Green = iota
	Red
	White
	Levels = 5
)

// TextCell is a letter in the terminal's own font.
type TextCell struct {
	Ch  byte
	Hue int
}

// Frame is what a terminal shows, in braille dots: each character cell is two of
// them across and four down. In small windows text is kept as real characters.
type Frame struct {
	W, H  int     // in dots
	Pix   []uint8 // palette indexes of the lines
	Fills []uint8 // and of the shades of faces behind them
	Cells []TextCell
	said  []span // where there is text

	cap  float64 // letter height
	adv  float64 // letter advance
	lead float64 // line spacing
	big  float64 // unit of letters made of dots; 0 for the terminal's own
}

// span is the room that a piece of text takes.
type span struct{ x0, y0, x1, y1 float64 }

func (f *Frame) span(x, y float64, s string, align float64) span {
	x, y = x-align*float64(len(s))*f.adv, 4*math.Round(y/4)
	return span{x - 2, y, x + float64(len(s))*f.adv, y + f.lead}
}

// clearOf finds the place nearest to y where text hides no other.
func (f *Frame) clearOf(x, y float64, s string, align float64) float64 {
	free := func(y float64) bool {
		a := f.span(x, y, s, align)
		return a.y0 >= 0 && a.y1 <= float64(f.H) && !slices.ContainsFunc(f.said, func(b span) bool {
			return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1
		})
	}
	for off := 0.0; off < float64(f.H); off += 4 {
		if free(y + off) {
			return y + off
		}
		if free(y - off) {
			return y - off
		}
	}
	return y
}

func NewFrame(w, h int) *Frame {
	f := &Frame{W: w, H: h, Pix: make([]uint8, w*h), Fills: make([]uint8, w*h), Cells: make([]TextCell, (w/2)*(h/4))}
	f.letters(letterSize(w/2, h/4))
	return f
}

func (f *Frame) Clear() {
	clear(f.Cells)
	f.said = f.said[:0]
	clear(f.Fills)
	clear(f.Pix)
}

// letterSize is the unit of dot letters that suits a window. Panels are up to 62
// letters wide, and must fit.
func letterSize(cols, rows int) float64 {
	switch {
	case cols >= 250 && rows >= 74:
		return 1.5
	case cols >= 190 && rows >= 54:
		return 1
	}
	return 0
}

// letters chooses between the terminal's letters and larger ones made of dots.
func (f *Frame) letters(big float64) {
	f.big = big
	f.cap, f.adv, f.lead = 4, 2, 4
	if big > 0 {
		f.cap, f.adv, f.lead = math.Ceil(6*big), 2*math.Ceil((4*big+2)/2), 4*math.Ceil((6*big+2)/4)
	}
}

// shade is the palette index for a brightness in 0..1.
func shade(hue int, k float64) uint8 {
	lv := int(math.Ceil(math.Min(k, 1)*Levels - 0.25))
	if lv < 1 {
		return 0
	}
	return uint8(hue*Levels + lv)
}

// covers reports whether colour c should replace p: the brighter of two shades
// of one hue wins, and a new hue always does.
func covers(c, p uint8, hue int) bool {
	base := uint8(hue * Levels)
	return c != 0 && (p <= base || p > base+Levels || p < c)
}

// plot sets one dot.
func (f *Frame) plot(x, y, hue int, k float64) {
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return
	}
	p := &f.Pix[y*f.W+x]
	if c := shade(hue, k); covers(c, *p, hue) {
		*p = c
	}
}

// Line draws with brightness k in 0..1.
func (f *Frame) Line(x0, y0, x1, y1 float64, hue int, k float64) {
	a, b := 0.0, 1.0
	dx, dy := x1-x0, y1-y0
	for _, e := range [4][2]float64{{-dx, x0 + 2}, {dx, float64(f.W) + 2 - x0}, {-dy, y0 + 2}, {dy, float64(f.H) + 2 - y0}} {
		if e[0] == 0 {
			if e[1] < 0 {
				return
			}
			continue
		}
		if t := e[1] / e[0]; e[0] < 0 {
			a = math.Max(a, t)
		} else {
			b = math.Min(b, t)
		}
	}
	if a > b {
		return
	}
	x0, y0, x1, y1 = x0+a*dx, y0+a*dy, x0+b*dx, y0+b*dy

	steep := math.Abs(y1-y0) > math.Abs(x1-x0)
	if steep {
		x0, y0, x1, y1 = y0, x0, y1, x1
	}
	if x0 > x1 {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	m := 0.0
	if x1 > x0 {
		m = (y1 - y0) / (x1 - x0)
	}
	for x := int(math.Round(x0)); x <= int(math.Round(x1)); x++ {
		px, py := x, int(math.Round(y0+(math.Max(x0, math.Min(x1, float64(x)))-x0)*m))
		if steep {
			px, py = py, px
		}
		f.plot(px, py, hue, k)
	}
}

type Pt struct{ X, Y float64 }

// Fill blacks out a convex polygon, hiding whatever is behind it.
func (f *Frame) Fill(P []Pt) { f.fill(P, 0) }

// fill is Fill with a shade. In small windows only tanks have any, as scenery
// would be a blur.
func (f *Frame) fill(P []Pt, shade uint8) {
	if f.W < 220 && shade <= Levels {
		shade = 0
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range P {
		lo, hi = math.Min(lo, p.Y), math.Max(hi, p.Y)
	}
	lo, hi = math.Max(0, math.Ceil(lo)), math.Min(float64(f.H-1), math.Floor(hi))
	if !(lo <= hi) { // out of view, or not a number
		return
	}
	y0, y1 := int(lo), int(hi)
	for y := y0; y <= y1; y++ {
		a, b, fy := math.Inf(1), math.Inf(-1), float64(y)
		for i, p := range P {
			q := P[(i+1)%len(P)]
			if (p.Y <= fy) != (q.Y <= fy) {
				x := p.X + (fy-p.Y)*(q.X-p.X)/(q.Y-p.Y)
				a, b = math.Min(a, x), math.Max(b, x)
			}
		}
		// Compared before they become whole numbers: a row that only touches the
		// lowest edge has infinite ones, which x86 turns into negative numbers.
		if a, b := math.Max(0, math.Ceil(a)), math.Min(float64(f.W-1), math.Floor(b)); a <= b {
			xa, xb := int(a), int(b)
			clear(f.Pix[y*f.W+xa : y*f.W+xb+1])
			back := f.Fills[y*f.W+xa : y*f.W+xb+1]
			for i := range back {
				back[i] = shade
			}
		}
	}
}

// Box blacks out a rectangle, text included.
func (f *Frame) Box(x, y, w, h float64) {
	cols, rows := f.W/2, f.H/4
	for cy := max(0, int(y/4)); cy < min(rows, int(math.Ceil((y+h)/4))); cy++ {
		for cx := max(0, int(x/2)); cx < min(cols, int(math.Ceil((x+w)/2))); cx++ {
			f.Cells[cy*cols+cx] = TextCell{}
		}
	}
	f.Fill([]Pt{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}})
}

func (f *Frame) Circle(x, y, r float64, hue int) {
	n := int(math.Max(24, math.Min(160, r*2)))
	px, py := x+r, y
	for i := 1; i <= n; i++ {
		s, c := math.Sincos(float64(i) / float64(n) * 2 * math.Pi)
		qx, qy := x+c*r, y+s*r
		f.Line(px, py, qx, qy, hue, 1)
		px, py = qx, qy
	}
}

// Text draws s with its top at y. align: 0 left, .5 centre, 1 right.
func (f *Frame) Text(x, y float64, s string, hue int, align float64) {
	s = strings.ToUpper(s)
	f.said = append(f.said, f.span(x, y, s, align))
	x -= align * float64(len(s)) * f.adv
	if f.big > 0 {
		x, y = 2*math.Round(x/2), 4*math.Round(y/4)
		f.Box(x-2, y, float64(len(s))*f.adv+2, f.cap+1)
		f.Strokes(x, y, f.big, f.adv, s, hue)
		return
	}
	cx, cy, cols := int(math.Round(x/2)), int(math.Round(y/4)), f.W/2
	for i := 0; i < len(s); i++ {
		if c := cx + i; c >= 0 && c < cols && cy >= 0 && cy < f.H/4 {
			f.Cells[cy*cols+c] = TextCell{s[i], hue}
		}
	}
}

// Strokes draws vector lettering; u is the size of one unit of the 4x6 glyph.
func (f *Frame) Strokes(x, y, u, adv float64, s string, hue int) {
	for i := 0; i < len(s); i++ {
		for _, path := range strings.Split(glyphs[s[i]], "|") {
			pts := strings.Fields(path)
			for j := 1; j < len(pts); j++ {
				p, q := pts[j-1], pts[j]
				g := func(c byte) float64 { return math.Round(float64(c-'0') * u) }
				X, Y := math.Round(x), math.Round(y)
				f.Line(X+g(p[0]), Y+g(p[1]), X+g(q[0]), Y+g(q[1]), hue, 1)
			}
		}
		x += adv
	}
}

// Each glyph is a set of polylines; each point is two digits, x then y.
var glyphs = map[byte]string{
	'A': "06 02 20 42 46|04 44", 'B': "00 30 41 42 33 03|33 44 45 36 06 00", 'C': "40 00 06 46",
	'D': "00 20 42 44 26 06 00", 'E': "40 00 06 46|03 33", 'F': "40 00 06|03 33",
	'G': "42 40 00 06 46 44 24", 'H': "00 06|40 46|03 43", 'I': "00 40|20 26|06 46",
	'J': "40 46 26 04", 'K': "00 06|40 03 46", 'L': "00 06 46", 'M': "06 00 22 40 46",
	'N': "06 00 46 40", 'O': "00 40 46 06 00", 'P': "06 00 40 43 03", 'Q': "00 40 44 26 06 00|24 46",
	'R': "06 00 40 43 03|13 46", 'S': "40 00 03 43 46 06", 'T': "00 40|20 26", 'U': "00 06 46 40",
	'V': "00 26 40", 'W': "00 06 24 46 40", 'X': "00 46|40 06", 'Y': "00 22 40|22 26", 'Z': "00 40 06 46",
	'0': "00 40 46 06 00|05 41", '1': "11 20 26", '2': "00 40 43 03 06 46", '3': "00 40 46 06|03 43",
	'4': "00 03 43|40 46", '5': "40 00 02 32 43 45 36 06", '6': "40 00 06 46 43 03", '7': "00 40 46",
	'8': "00 40 46 06 00|03 43", '9': "43 03 00 40 46",
	'?': "00 40 43 23 24|25 26", ',': "25 16", '+': "03 43|21 25", '-': "03 43", '_': "06 46", '.': "25 26", ':': "21 22|24 25", '/': "06 40",
	'!': "20 24|25 26", '"': "10 12|30 32", '#': "10 16|30 36|02 42|04 44", '$': "41 01 03 43 45 05|20 26",
	'%': "40 06|00 10 11 01 00|35 45 46 36 35", '&': "46 11 10 30 31 04 06 26 44", '\'': "20 22",
	'(': "30 21 25 36", ')': "10 21 25 16", '*': "21 25|12 34|32 14", ';': "21 22|24 25 16",
	'<': "41 03 45", '=': "02 42|04 44", '>': "01 43 05", '@': "33 23 22 32 34 44 40 00 06 46",
	'[': "30 10 16 36", '\\': "00 46", ']': "10 30 36 16", '^': "02 20 42", '`': "10 21",
	'{': "30 20 22 13 24 26 36", '|': "20 26", '}': "10 20 22 33 24 26 16", '~': "03 12 34 43",
}
