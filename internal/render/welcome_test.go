package render

import (
	"slices"
	"strings"
	"testing"
)

// The welcome says who came and how to go on, in windows of any size.
func TestWelcomeFits(t *testing.T) {
	for cols := 1; cols <= 266; cols += 5 {
		for _, rows := range []int{2, 3, 4, 6, 9, 12, 15, 20, 24, 30, 40, 55, 60, 80} {
			f := NewFrame(cols*2, (rows-1)*4)
			RenderWelcome(f, "a_very-long.name with everything", cols, rows, 266, 80, Lobby{Online: 3, Max: 8}, 8.1)
			var text strings.Builder
			lit := 0
			for i, c := range f.Cells {
				if i%cols == 0 {
					text.WriteByte(' ')
				}
				if c.Ch != 0 {
					text.WriteByte(c.Ch)
				}
			}
			for _, p := range f.Pix {
				if p != 0 {
					lit++
				}
			}
			// Either as characters, or as dots.
			want := "PRESS ANY KEY TO CONTINUE"
			if cols < MinCols || rows < MinRows {
				want = "MAKE IT AT LEAST 80 X 24 TO PLAY"
			}
			if got := strings.Join(strings.Fields(text.String()), " "); cols >= 36 && !strings.Contains(got, want) && (got != "" || lit < 300) {
				t.Errorf("%dx%d: %q, %d dots", cols, rows, got, lit)
			}
			if rows < 15 || cols < 40 {
				continue
			}
			// One tank drives about and shoots.
			drive := func(now float64) *Frame {
				f := NewFrame(cols*2, (rows-1)*4)
				NewView(f, 0, 0, 0, 1.2).patrol(now)
				return f
			}
			var last []uint8
			moves, shots, away := 0, 0, 0
			for now := 0.0; now < 26; now += .5 {
				p := drive(now).Pix
				if !slices.Equal(p, last) {
					moves++
				}
				if slices.Max(p) > 2*Levels {
					shots++
				}
				if slices.Max(p) == 0 {
					away++
				}
				last = p
			}
			if moves < 45 || shots < 3 || away > 0 {
				t.Errorf("%dx%d: of 52 views, %d moved, %d had a shot and %d no tank", cols, rows, moves, shots, away)
			}
		}
	}
}

func TestWelcomeFlashes(t *testing.T) {
	shows := func(now float64) bool {
		f := NewFrame(160, 92)
		RenderWelcome(f, "ann", 80, 24, 266, 80, Lobby{Online: 3, Max: 8}, now)
		var b []byte
		for _, c := range f.Cells {
			b = append(b, c.Ch)
		}
		return strings.Contains(string(b), "PRESS ANY KEY TO CONTINUE")
	}
	if !shows(3.2) || shows(3.8) || !shows(4.2) {
		t.Error("the last line does not flash")
	}
}

// The message has the terminal's own letters wherever the game does.
func TestWelcomeLetters(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {189, 60}, {207, 50}, {207, 60}, {266, 80}} {
		f := NewFrame(size[0]*2, (size[1]-1)*4)
		game := f.big == 0
		RenderWelcome(f, "ann", size[0], size[1], 266, 80, Lobby{Online: 3, Max: 8}, 3.2)
		own := slices.ContainsFunc(f.Cells, func(c TextCell) bool { return c.Ch != 0 })
		if own != game {
			t.Errorf("%v: the terminal's letters: %v, in the game: %v", size, own, game)
		}
	}
}

// The welcome says how many play, and who is next when the game is full.
func TestWelcomeLobby(t *testing.T) {
	line := []string{"BOB", "CY", "DEE", "EVE", "FAY"}
	for _, c := range []struct {
		lobby Lobby
		want  []string
		not   string
	}{
		{Lobby{Online: 0, Max: 8}, []string{"PLAYERS ONLINE 0 OF 8", "PRESS ANY KEY TO CONTINUE"}, "NEXT IN"},
		{Lobby{Online: 8, Max: 8, Full: true}, []string{"PLAYERS ONLINE 8 OF 8", "PRESS ANY KEY TO JOIN THE LINE"}, "NEXT IN"},
		{Lobby{Online: 8, Max: 8, Full: true, Line: line[:2], Place: 2}, []string{"NEXT IN: BOB, CY", "YOU ARE NUMBER 2 IN LINE"}, "PRESS"},
		{Lobby{Online: 8, Max: 8, Full: true, Line: line, Note: "Still there?"}, []string{"NEXT IN: BOB, CY, DEE +2", "STILL THERE?", "JOIN THE LINE"}, "EVE"},
	} {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			f := NewFrame(size[0]*2, (size[1]-1)*4)
			RenderWelcome(f, "ann", size[0], size[1], 266, 80, c.lobby, 3.2)
			var b strings.Builder
			for _, cell := range f.Cells {
				if cell.Ch == 0 {
					cell.Ch = ' '
				}
				b.WriteByte(cell.Ch)
			}
			for _, want := range c.want {
				if !strings.Contains(b.String(), want) {
					t.Errorf("%v %+v: no %q", size, c.lobby, want)
				}
			}
			if strings.Contains(b.String(), c.not) {
				t.Errorf("%v %+v: has %q", size, c.lobby, c.not)
			}
		}
	}
}

// The same goes where letters are made of dots, and the picture always has room.
func TestWelcomeLobbyInDots(t *testing.T) {
	draw := func(cols, rows int, l Lobby) []uint8 {
		f := NewFrame(cols*2, (rows-1)*4)
		l.Online, l.Max = 8, 8
		RenderWelcome(f, "ann", cols, rows, 266, 80, l, 3.2)
		return f.Pix
	}
	for _, size := range [][2]int{{190, 55}, {266, 80}} {
		full := draw(size[0], size[1], Lobby{Full: true})
		for what, l := range map[string]Lobby{"line": {Full: true, Line: []string{"BOB"}}, "note": {Full: true, Note: "Still there?"}, "joining": {Full: true, Joining: 1}} {
			if slices.Equal(full, draw(size[0], size[1], l)) {
				t.Errorf("%v: no %s", size, what)
			}
		}
	}
	picture := draw(80, 24, Lobby{Full: true, Joining: 1, Place: 12, Note: "Still there? Press any key: 29 s", Line: []string{"SIXTEEN_LETTERS1-2", "SIXTEEN_LETTERS2-3", "SIXTEEN_LETTERS3-4", "D"}})
	if slices.Max(picture) == 0 {
		t.Error("no picture in the smallest window")
	}
}

// Windows too small say what matters most, whatever else there is to say.
func TestWelcomeTooSmall(t *testing.T) {
	for _, size := range [][2]int{{79, 24}, {80, 23}, {40, 10}, {40, 5}} {
		f := NewFrame(size[0]*2, (size[1]-1)*4)
		RenderWelcome(f, "ann", size[0], size[1], 266, 80, Lobby{Online: 8, Max: 8, Full: true, Place: 2, Line: []string{"BOB", "ANN"}, Note: "Still there?"}, 3.8)
		var b []byte
		for _, c := range f.Cells {
			b = append(b, c.Ch)
		}
		for _, want := range []string{"MAKE IT AT LEAST 80 X 24 TO PLAY", "STILL THERE?", "NUMBER 2 IN LINE"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%v: no %q", size, want)
			}
		}
	}
}
