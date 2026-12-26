// Package term speaks to terminals: it encodes frames as characters and reads keys.
package term

import (
	"bytes"
	"fmt"
	"zattlebone/internal/render"
)

// Encoder turns frames into escape sequences.
type Encoder struct {
	last  *render.Frame // the frame drawn last time; a new one starts afresh
	cells []cell        // what the terminal shows now
}

var dotBit = [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}

// colour256 has the entry of the usual 256 colours for each palette index: all
// terminals have these, and they take fewer bytes than exact ones.
var colour256 = [3*render.Levels + 1]int{16, 233, 22, 28, 34, 84, 52, 88, 124, 167, 203, 235, 238, 245, 250, 255}

// cell is a character and the palette indexes of its colours.
type cell struct {
	ch     rune
	fg, bg uint8
}

// cellAt is what the character at a place shows: a letter, or the lines as dots
// over the shade of the face behind them.
func cellAt(f *render.Frame, cx, cy int) cell {
	c := cell{ch: ' '}
	if t := f.Cells[cy*(f.W/2)+cx]; t.Ch != 0 {
		if t.Ch != ' ' {
			c.ch, c.fg = rune(t.Ch), uint8(t.Hue*render.Levels+render.Levels)
		}
		return c
	}
	var dots rune
	var shades [3*render.Levels + 1]uint8 // how many dots have each
	level := func(p uint8) uint8 { return (p-1)%render.Levels + 1 }
	for y := range 4 {
		at := (cy*4+y)*f.W + cx*2
		for x := range 2 {
			shades[f.Fills[at+x]]++
			if p := f.Pix[at+x]; p != 0 {
				dots |= dotBit[y][x]
				if c.fg == 0 || level(p) > level(c.fg) {
					c.fg = p
				}
			}
		}
	}
	if shades[0] <= 3 { // mostly on a face
		for i := 1; i < len(shades); i++ {
			if shades[i] > 0 && (c.bg == 0 || shades[i] > shades[c.bg]) {
				c.bg = uint8(i)
			}
		}
	}
	if c.fg == c.bg {
		c.fg = 0 // would not show
	} else if dots != 0 {
		c.ch = 0x2800 + dots
	}
	return c
}

// Encode appends the characters that changed since the last frame.
func (e *Encoder) Encode(out *bytes.Buffer, f *render.Frame) {
	out.WriteString("\x1b[?2026h\x1b[H") // synchronised update: no tearing
	cols, rows := f.W/2, f.H/4
	if e.last != f { // a new frame means a cleared screen
		e.last, e.cells = f, make([]cell, cols*rows)
		for i := range e.cells {
			e.cells[i].ch = -1
		}
	}
	fg, bg, atX, atY := -1, -1, -1, -1
	for cy := range rows {
		for cx := range cols {
			c := cellAt(f, cx, cy)
			if e.cells[cy*cols+cx] == c {
				continue
			}
			e.cells[cy*cols+cx] = c
			if atX != cx || atY != cy {
				fmt.Fprintf(out, "\x1b[%d;%dH", cy+1, cx+1)
			}
			atX, atY = cx+1, cy
			if c.ch != ' ' && int(c.fg) != fg {
				fg = int(c.fg)
				fmt.Fprintf(out, "\x1b[38;5;%dm", colour256[fg])
			}
			if int(c.bg) != bg {
				bg = int(c.bg)
				fmt.Fprintf(out, "\x1b[48;5;%dm", colour256[bg])
			}
			out.WriteRune(c.ch)
		}
	}
	if bg > 0 { // whatever is cleared or written next is black
		out.WriteString("\x1b[48;5;16m")
	}
	out.WriteString("\x1b[?2026l")
}
