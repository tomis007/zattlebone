package render

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"zattlebone/internal/game"
)

// blocks has the outlines of the logo's letters, as glyphs has strokes: x and y
// in a box of 9 by 9, as pairs of digits.
var blocks = map[byte]string{
	'Z': "00 90 92 47 97 99 09 07 52 02 00",
	'A': "09 30 60 99 69 57 37 29 09|42 35 55 42",
	'T': "00 90 92 62 69 39 32 02 00",
	'L': "00 30 37 97 99 09 00",
	'E': "00 90 92 32 34 74 76 36 37 97 99 09 00",
	'B': "00 70 91 93 84 95 98 79 09 00|32 62 63 32|36 66 67 37 36",
	'O': "00 90 99 09 00|32 62 67 37 32",
	'N': "00 30 65 60 90 99 69 34 39 09 00",
}

// logo draws the name in two rows of outlines that lean back into the distance,
// between two heights.
func (f *Frame) logo(top, bottom float64) {
	high := bottom - top
	wide := math.Min(float64(f.W)*.46, high*1.9) // half of the foot
	// across is -1..1, down 0..1; what is farther up is smaller and closer together.
	at := func(across, down float64) Pt {
		far := 1 / (1 + .75*(1-down)) // 1 at the foot
		y := (far - 1/1.75) / (1 - 1/1.75)
		return Pt{float64(f.W)/2 + across*wide*far, top + y*high}
	}
	row := func(word string, from, to, half float64, depth float64) {
		each := 2 * half / float64(len(word))
		for i := range len(word) {
			left := -half + each*float64(i)
			for _, path := range strings.Split(blocks[word[i]], "|") {
				var last Pt
				for j, p := range strings.Fields(path) {
					q := at(left+each*(.06+.88*float64(p[0]-'0')/9), from+(to-from)*float64(p[1]-'0')/9+depth)
					if j > 0 {
						hue, k := Green, 1.0
						if depth > 0 {
							k = .45
						}
						f.Line(last.X, last.Y, q.X, q.Y, hue, k)
						if depth == 0 && f.W >= 360 { // bolder
							f.Line(last.X+1, last.Y, q.X+1, q.Y, hue, k)
						}
					}
					last = q
				}
			}
		}
	}
	// Nothing shows through the letters.
	for _, r := range [][3]float64{{0, .505, 1}, {.505, 1, .72}} {
		f.Fill([]Pt{at(-r[2], r[0]), at(r[2], r[0]), at(r[2], r[1]), at(-r[2], r[1])})
	}
	if f.W >= 220 { // a second outline behind, for thickness
		row("ZATTLE", 0, .47, 1, .035)
		row("BONE", .54, .965, .72, .035)
	}
	row("ZATTLE", 0, .47, 1, 0)
	row("BONE", .54, .965, .72, 0)
}

// wrap breaks text into lines of at most n letters.
func wrap(text string, n int) (lines []string) {
	now := ""
	for _, word := range strings.Fields(text) {
		if now != "" && len(now)+1+len(word) > n {
			lines, now = append(lines, now), ""
		}
		now = strings.TrimSpace(now + " " + word)
	}
	return append(lines, now)
}

// patrol draws a tank that drives a figure of eight on the plain, and shoots.
func (v *View) patrol(now float64) {
	const middle, deep, round = 33.0, 11.0, 26.0 // units, units and seconds
	const every, speed, life = 3.2, 45.0, 1.6
	wide := math.Min(30, middle*v.cx/v.focal*.72)
	// where gives its place, as far ahead and to the right of the eye, and heading.
	where := func(t float64) (x, z, heading float64) {
		a := t * 2 * math.Pi / round
		right, ahead := -wide*math.Cos(a), middle+deep*math.Sin(2*a)
		dr, da := wide*math.Sin(a), 2*deep*math.Cos(2*a)
		return ahead*v.sin + right*v.cos, ahead*v.cos - right*v.sin, math.Atan2(da*v.sin+dr*v.cos, da*v.cos-dr*v.sin)
	}
	type thing struct {
		ahead float64
		draw  func()
	}
	var all []thing
	add := func(x, y, z float64, draw func()) { all = append(all, thing{x*v.sin + z*v.cos, draw}) }
	x, z, heading := where(now)
	ago := math.Mod(now, every)
	add(x, 0, z, func() {
		v.Tank(game.Standard, x, 0, z, heading)
		if ago < game.FlashTime {
			v.hue = White
			v.DrawAt(tanks[game.Standard].flash(0, ago), x, 0, z, heading)
			v.hue = Green
		}
	})
	if now >= every && ago < life {
		x, z, heading := where(now - ago)
		gone := muzzleGap + ago*speed
		s := game.Shot{X: x + math.Sin(heading)*gone, Y: game.ShellHeight, Z: z + math.Cos(heading)*gone, A: heading, Gone: gone}
		v.trail(s, White, add)
		add(s.X, s.Y, s.Z, func() {
			v.hue = White
			v.DrawAt(shell, s.X, 0, s.Z, heading)
			v.hue = Green
		})
	}
	slices.SortStableFunc(all, func(a, b thing) int { return cmp.Compare(b.ahead, a.ahead) })
	for _, t := range all {
		t.draw()
	}
}

// MinCols and MinRows are the smallest window in which one can join.
const MinCols, MinRows = 80, 24

// Lobby is what the welcome says about the game and the line for it.
type Lobby struct {
	Online, Max int
	Joining     int      // places kept for people who are about to start
	Full        bool     // newcomers have to wait
	Place       int      // in the line, from 1; 0 if not in it
	Line        []string // names of those waiting, the next one first
	Note        string   // a message for this player only
}

// next lists the first few in line.
func (l Lobby) next() string {
	const most = 3
	text := "Next in: " + strings.Join(l.Line[:min(most, len(l.Line))], ", ")
	if more := len(l.Line) - most; more > 0 {
		text += fmt.Sprintf(" +%d", more)
	}
	return text
}

// RenderWelcome draws the first screen, for a window of cols by rows characters
// that would best be bestCols by bestRows, some seconds after it opened. The last
// line flashes, except for those who can only wait, or have to enlarge the window.
func RenderWelcome(f *Frame, user string, cols, rows, bestCols, bestRows int, lobby Lobby, now float64) {
	lit := math.Mod(now, 1) < .65
	f.Clear()
	W, H := float64(f.W), float64(f.H)
	type line struct {
		text string
		hue  int
		gap  float64 // above it, in lines
		drop int     // the highest go first where there is no room; 0 stays
	}
	small := cols < MinCols || rows < MinRows
	hello := strings.TrimSpace("Welcome " + user)
	start, startHue := "Press any key to continue", Green
	place := ""
	if lobby.Place > 0 {
		place = fmt.Sprintf("You are number %d in line", lobby.Place)
	}
	switch {
	case small:
		start, startHue = fmt.Sprintf("Make it at least %d x %d to play", MinCols, MinRows), White
	case lobby.Place > 0:
		start, startHue = place, White
	case lobby.Full:
		start = "Press any key to join the line"
	}
	online := fmt.Sprintf("Players online %d of %d", lobby.Online, lobby.Max)
	if lobby.Joining > 0 {
		online += fmt.Sprintf(", %d joining", lobby.Joining)
	}
	size := fmt.Sprintf("Window %d x %d", cols, rows)
	texts := []line{{hello, Red, 0, 4}, {size, White, .75, 6}}
	if cols < bestCols || rows < bestRows {
		texts[1].text = fmt.Sprintf("%s, best %d x %d", size, bestCols, bestRows)
		texts = append(texts, line{"Adjust font size", White, 0, 7})
	}
	texts = append(texts, line{online, White, .75, 3})
	if len(lobby.Line) > 0 {
		texts = append(texts, line{lobby.next(), White, 0, 5})
	}
	if lobby.Note != "" {
		texts = append(texts, line{lobby.Note, Red, 0, 1})
	}
	if small && place != "" {
		texts = append(texts, line{place, White, 0, 2})
	}
	texts = append(texts, line{start, startHue, 1, 0})

	// The letters are as large as in the game.
	lay := func(gaps bool) (lines []line, high float64) {
		for _, t := range texts {
			for i, s := range wrap(t.text, max(1, int(W*.94/f.adv))) {
				l := line{text: s, hue: t.hue}
				if i == 0 && gaps {
					l.gap = t.gap
					if f.big == 0 {
						l.gap = math.Ceil(t.gap)
					}
				}
				lines = append(lines, l)
				high += f.lead * (1 + l.gap)
			}
		}
		return lines, high
	}
	lines, high := lay(true)
	for high > H {
		if lines, high = lay(false); high <= H || len(texts) == 1 {
			break
		}
		least := slices.MaxFunc(texts, func(a, b line) int { return cmp.Compare(a.drop, b.drop) })
		texts = slices.DeleteFunc(texts, func(t line) bool { return t == least })
	}
	room := H - high - f.lead // for the picture
	y := room
	if room < 36 || W < 80 {
		y = math.Max(0, (H-high)/2)
	} else {
		v := NewView(f, 0, 0, 0, 1.2)
		v.horizon = room * .9
		v.Sky(0)
		v.patrol(now)
		f.logo(math.Max(2, H*.02), room*.84)
	}
	for _, l := range lines {
		y += l.gap * f.lead
		if lit || l.hue != Green { // only the last is green
			f.Text(W/2, y, l.text, l.hue, .5)
		}
		y += f.lead
	}
}
