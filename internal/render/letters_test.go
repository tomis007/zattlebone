package render

import (
	"strings"
	"testing"
	"zattlebone/internal/game"
)

// Large windows have letters made of dots, small ones the terminal's own.
func TestLetterSizes(t *testing.T) {
	w := game.NewWorld()
	id, _, _ := w.Join("ann")
	for _, c := range []struct {
		cols, rows int
		big        bool
	}{{80, 23, false}, {120, 39, false}, {200, 59, true}, {266, 79, true}} {
		f := NewFrame(c.cols*2, c.rows*4)
		Render(f, w, w.Find(id), UI{})
		letters := 0
		for _, cell := range f.Cells {
			if cell.Ch > ' ' {
				letters++
			}
		}
		if (letters == 0) != c.big {
			t.Errorf("%dx%d: %d small letters", c.cols, c.rows, letters)
		}
		for screen := range ControlsScreen + 1 { // panels fit
			Render(f, w, w.Find(id), UI{Screen: screen})
			if x, y := panel(f, 62, 20, "Test"); c.big && (x < 0 || y <= 0) {
				t.Errorf("%dx%d: panel at %v,%v", c.cols, c.rows, x, y)
			}
		}
	}
}

// Shades are kept apart from the lines, and only tanks have them in small windows.
func TestShades(t *testing.T) {
	face := []Pt{{10, 10}, {60, 10}, {60, 60}, {10, 60}}
	for _, c := range []struct {
		w    int
		hue  int
		want bool
	}{{400, Green, true}, {160, Green, false}, {160, Red, true}} {
		f := NewFrame(c.w, 92)
		f.Line(0, 30, 80, 30, White, 1)
		f.fill(face, uint8(c.hue*Levels+1))
		at := 30*f.W + 30
		if f.Pix[at] != 0 || (f.Fills[at] != 0) != c.want {
			t.Errorf("width %d, hue %d: line %d, shade %d", c.w, c.hue, f.Pix[at], f.Fills[at])
		}
		f.Clear()
		if f.Fills[at] != 0 {
			t.Error("not cleared")
		}
	}
}

// Heavies see their own front shield, and its label says how long it lasts.
func TestOwnShieldShows(t *testing.T) {
	me := &game.Tank{ID: 1, Class: game.Heavy, Active: 2.5, Cool: 11}
	w := &game.World{Tanks: []*game.Tank{me}}
	f := NewFrame(240, 160)
	posts := func() int { // one on each side of the sights
		Render(f, w, me, UI{})
		return count(f, White, 30, 60, 80, 120) + count(f, White, 160, 60, 210, 120)
	}
	if n := posts(); n < 80 {
		t.Errorf("%d dots of the shield", n)
	}
	if got := words(f); !strings.Contains(got, "FRONT SHIELD 3") {
		t.Errorf("no label:%s", got)
	}
	me.Active = 0
	if n := posts(); n > 20 { // a few stars
		t.Errorf("%d dots without a shield", n)
	}
}

// A row through the lowest edge of a shape crosses none of its sides. On x86 this
// once crashed the game, so run these tests there too: see the README.
func TestShapesWithWholeEdges(t *testing.T) {
	f := NewFrame(414, 236)
	for i := range f.Pix {
		f.Pix[i] = 1
	}
	f.Box(38, 124, 38, 7) // as behind a name on the start screen
	for _, P := range [][]Pt{{{-20, 5}, {-10, 5}, {-10, 9}, {-20, 9}}, {{500, 5}, {510, 5}, {510, 9}, {500, 9}}, {{5, 5}, {9, 5}, {7, 5}}} {
		f.Fill(P) // to the left, to the right, and flat
	}
	gone := 0
	for _, p := range f.Pix {
		if p == 0 {
			gone++
		}
	}
	if gone != 39*7 {
		t.Errorf("cleared %d dots", gone)
	}
}
