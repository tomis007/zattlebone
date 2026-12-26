package render

import (
	"testing"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"
)

// A note shows on every screen, and hides no other text.
func TestNoteHidesNothing(t *testing.T) {
	const note = "Still there? Press any key: 29 s"
	w := game.NewWorld()
	id, _, _ := w.Join("ann")
	w.Join("rook")
	w.Tanks[1].X, w.Tanks[1].Z, w.Tanks[1].Shield = 0, -40, 0
	top := make([]scores.Entry, 10)
	for i := range top {
		top[i] = scores.Entry{Name: "SOMEONE", Points: 1000}
	}
	for name, change := range map[string]func(c *game.World, me *game.Tank, ui *UI){
		"battle":     func(*game.World, *game.Tank, *UI) {},
		"help":       func(_ *game.World, _ *game.Tank, ui *UI) { ui.Help = true },
		"scoreboard": func(_ *game.World, _ *game.Tank, ui *UI) { ui.Screen = 1 },
		"scores":     func(_ *game.World, _ *game.Tank, ui *UI) { ui.Screen, ui.Scores = 2, top },
		"record":     func(_ *game.World, _ *game.Tank, ui *UI) { ui.Screen, ui.Record = 3, &scores.Record{Rounds: 3} },
		"controls":   func(_ *game.World, _ *game.Tank, ui *UI) { ui.Screen = ControlsScreen },
		"destroyed":  func(_ *game.World, me *game.Tank, _ *UI) { me.Dead, me.KilledBy = 2, "ROOK" },
		"results": func(c *game.World, _ *game.Tank, _ *UI) {
			c.Over, c.Winner, c.Medals = 10, "ROOK wins", []game.Medal{{Title: "Best streak", Name: "ROOK", Detail: "5 in a row"}, {Title: "Longest shot", Name: "ANN", Detail: "112 units"}}
		},
		"replay": func(c *game.World, me *game.Tank, _ *UI) {
			c.Past = c.Snapshot()
			me.Dead, me.Down, me.Killer, me.KilledBy = 2, 2.5, c.Tanks[1].ID, "ROOK"
		},
	} {
		for _, size := range [][2]int{{80, 24}, {80, 30}, {120, 40}, {190, 55}, {200, 60}, {266, 80}} {
			c := w.Snapshot()
			me, ui := c.Find(id), UI{Status: "Valley  30 fps  20 ms"}
			change(c, me, &ui)
			f := NewFrame(size[0]*2, (size[1]-1)*4)
			Render(f, c, me, ui)
			before := len(f.said)
			ui.Note = note
			Render(f, c, me, ui)
			if len(f.said) != before+1 {
				t.Errorf("%s at %v: no note", name, size)
				continue
			}
			n := f.said[before]
			if n.x0 < 0 || n.y0 < 0 || n.x1 > float64(f.W) || n.y1 > float64(f.H) {
				t.Errorf("%s at %v: the note is cut off", name, size)
			}
			for _, o := range f.said[:before] {
				if n.x0 < o.x1 && o.x0 < n.x1 && n.y0 < o.y1 && o.y0 < n.y1 {
					t.Errorf("%s at %v: the note hides text", name, size)
				}
			}
		}
	}
}
