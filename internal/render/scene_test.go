package render

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"
)

// paint is roughly the colour of a palette index.
func paint(p uint8) color.Color {
	if p == 0 {
		return color.Black
	}
	c, k := [][3]int{{70, 255, 120}, {255, 80, 64}, {225, 240, 228}}[(p-1)/Levels], []int{13, 30, 52, 76, 100}[(p-1)%Levels]
	return color.RGBA{uint8(c[0] * k / 100), uint8(c[1] * k / 100), uint8(c[2] * k / 100), 255}
}

// Set ZB_SHOTS to a folder to save pictures of every screen, without small letters.
func TestScreens(t *testing.T) {
	dir := os.Getenv("ZB_SHOTS")
	top := []scores.Entry{{Name: "ROOK", Points: 17000}, {Name: "ANN", Points: 12000}}
	w := game.NewWorld()
	id, _, _ := w.Join("ann")
	w.Join("rook")
	me := w.Find(id)
	me.X, me.Z, me.A, me.Points = 0, 0, 0, 7000
	w.Tanks[1].X, w.Tanks[1].Z, w.Tanks[1].Shield, w.Tanks[1].CPU = -20, -30, 0, true
	w.Saucer = game.Saucer{X: 6, Z: 24, Live: true}
	w.Missile = game.Missile{X: -4, Z: 20, A: 2.5, Live: true, Target: id}
	w.Time = 3
	for name, draw := range map[string]func(*Frame){
		"title": func(f *Frame) {
			RenderTitle(f, w, "ANN", UI{Scores: top, Class: game.Lancer, Record: &scores.Record{Rounds: 31, Wins: 6, Kills: 144}})
		},
		"abilities": func(f *Frame) { // smoke, a front shield, a hit and a ping
			c := w.Snapshot()
			c.Rules.Mode = "teams"
			m := c.Find(id)
			m.Team, m.Cool, m.Mark, m.MarkKill, m.Call = 1, 9, .3, true, game.Notice{Text: "Double kill"}
			c.Missile.Live, c.Saucer.Live = false, false
			c.Tanks = []*game.Tank{m, {ID: 7, Name: "HEAVY", Team: 2, X: 7, Z: 18, A: 3.4, Class: game.Heavy, Active: 2},
				{ID: 8, Name: "UNSEEN", Team: 2, X: -14, Z: 48, A: 3}}
			c.Smoke = []game.Cloud{{X: -8, Z: 27, Age: 2}}
			c.Feed = []game.Notice{{Text: "ANN destroyed ROOK"}}
			c.Pings = []game.Ping{{X: 16, Z: 50, Team: 1, Name: "MIRA"}}
			Render(f, c, m, UI{})
		},
		"reload": func(f *Frame) { // a gun reloading, and a damaged Heavy that throws sparks
			c := game.NewWorld()
			id, _, _ := c.JoinAs("ann", "", game.Heavy)
			c.SetInput(id, game.Input{Fire: true})
			for range 10 {
				c.Step(.03)
			}
			c.Choose(id, game.Scout)
			d := c.Snapshot()
			m := d.Find(id)
			m.X, m.Z, m.A, m.Y = 0, 0, 0, 0
			d.Time = 2.2 - .37*50 + 22 + .15
			d.Tanks = []*game.Tank{m, {ID: 50, Name: "HURT", X: 3, Z: 18, A: 2.5, Class: game.Heavy, Damage: 1}}
			Render(f, d, m, UI{})
		},
		"zoom": func(f *Frame) {
			c := game.NewWorld().Snapshot()
			c.Tanks = []*game.Tank{{ID: 1, Name: "ANN", X: 30, Z: 0, A: .6, Class: game.Lancer, Active: 2}, {ID: 2, Name: "ROOK", X: 60, Z: 40, Y: 3.93, A: 3, Class: game.Heavy}}
			Render(f, c, c.Tanks[0], UI{})
		},
		"levels": func(f *Frame) {
			c := game.NewWorld().Snapshot()
			c.Tanks = []*game.Tank{{ID: 1, Name: "ANN", X: 30, Z: 0, A: .6}, {ID: 2, Name: "ROOK", X: 60, Z: 40, Y: 3.93, A: 3, Class: game.Heavy},
				{ID: 3, Name: "MIRA", X: 82, Z: 59, Y: 5, A: 4, Class: game.Lancer}, {ID: 4, Name: "BOB", X: 80, Z: 66, A: 2, Class: game.Scout}}
			Render(f, c, c.Tanks[0], UI{})
		},
		"bridge": func(f *Frame) {
			c := game.NewWorld()
			c.Change(func(r *game.Rules) { r.Arena, r.Mode, r.Win = "canyon", "hill", 60 })
			d := c.Snapshot()
			d.Tanks = []*game.Tank{{ID: 1, Name: "ANN", Team: 1, X: 40, Z: 26, Y: 5.5, A: -1.75}, {ID: 2, Name: "ROOK", Team: 2, X: 10, Z: 26, Y: 5.5, A: 1.4},
				{ID: 3, Name: "MIRA", Team: 2, X: 12, Z: 10, A: .4, Class: game.Heavy}, {ID: 4, Name: "BOB", Team: 1, X: 22, Z: 25, A: 2}}
			Render(f, d, d.Tanks[0], UI{})
		},
		"road": func(f *Frame) {
			c := game.NewWorld()
			c.Change(func(r *game.Rules) { r.Arena = "city" })
			d := c.Snapshot()
			d.Tanks = []*game.Tank{{ID: 1, Name: "ANN", X: 58, Z: -110, A: -.2}, {ID: 2, Name: "ROOK", X: 51, Z: -60, Y: 5.5, A: 3}, {ID: 3, Name: "MIRA", X: 50, Z: -70, A: 1, Class: game.Heavy}}
			Render(f, d, d.Tanks[0], UI{})
		},
		"scores": func(f *Frame) { Render(f, w, me, UI{Screen: 1, Status: "status"}) },
		"events": func(f *Frame) { Render(f, w, me, UI{Note: "Still there? Press any key"}) },
		"high":   func(f *Frame) { Render(f, w, me, UI{Screen: 2, Scores: top}) },
		"won": func(f *Frame) {
			c := w.Snapshot()
			c.Over, c.Winner = 10, "ROOK wins"
			c.Tanks[0].Rank, c.Tanks[1].Rank = "Lieutenant", "Private"
			c.Medals = []game.Medal{{Title: "Best streak", Name: "ROOK", Detail: "5 in a row"}, {Title: "Longest shot", Name: "ANN", Detail: "112 units"}, {Title: "Sharpshooter", Name: "ROOK", Detail: "10 of 14 hit"}}
			Render(f, c, c.Find(id), UI{})
		},
		"record": func(f *Frame) {
			Render(f, w, me, UI{Screen: 3, Record: &scores.Record{Rounds: 31, Wins: 6, Kills: 144, Deaths: 96, Shots: 420, Hits: 171, Captures: 9, Best: 21000}})
		},
		"ctf": func(f *Frame) {
			c := w.Snapshot()
			c.Rules.Mode, c.Rules.Win = "ctf", 3
			m := c.Find(id)
			m.Team, m.X, m.Z, m.A, m.Boost = 1, -8, 40, .2, [3]float64{20, 0, 12}
			c.Tanks[1].Team, c.Tanks[2].Team = 2, 2
			c.Tanks[1].X, c.Tanks[1].Z = 14, 62
			c.Flags = [2]game.Flag{{X: 0, Z: 75, Home: true}, {X: 14, Z: 62, Carrier: c.Tanks[1].ID}}
			c.Pickups = []game.Pickup{{Kind: game.Rapid, X: -9, Z: 58}}
			Render(f, c, m, UI{})
		},
		"hill": func(f *Frame) {
			c := w.Snapshot()
			c.Rules.Mode, c.Rules.Win, c.Holder, c.Held = "hill", 60, 2, [3]float64{0, 12, 31}
			m := c.Find(id)
			m.Team, m.X, m.Z, m.A = 1, 5, -38, 0
			c.Tanks[1].Team, c.Tanks[1].X, c.Tanks[1].Z = 2, 3, 2
			c.Obstacles, c.Banner = game.Arenas[1].Obstacles, game.Notice{Text: "Canyon: first to hold the hill 60 seconds"}
			Render(f, c, m, UI{})
		},
		"replay": func(f *Frame) {
			c := w.Snapshot()
			m, k := c.Find(id), c.Tanks[1]
			k.X, k.Z, k.A = 0, -40, 0
			m.A = 2
			c.Past = c.Snapshot()
			k.Kills++
			m.Dead, m.Down, m.Killer, m.KilledBy = 2, 2.5, k.ID, k.Name
			Render(f, c, m, UI{})
		},
		"teams": func(f *Frame) {
			c := w.Snapshot()
			c.Rules.Mode = "teams"
			for i, k := range c.Tanks {
				k.Team = i%2 + 1
			}
			c.Tanks[2].X, c.Tanks[2].Z, c.Tanks[2].Shield = 5, 30, 0
			Render(f, c, c.Find(id), UI{})
		},
	} {
		for _, f := range []*Frame{NewFrame(160, 92), NewFrame(532, 316)} { // the smallest and the largest
			draw(f)
			if dir == "" || f.W < 500 {
				continue
			}
			img := image.NewRGBA(image.Rect(0, 0, f.W, f.H))
			for i, p := range f.Pix {
				if p == 0 {
					p = f.Fills[i]
				}
				img.Set(i%f.W, i/f.W, paint(p))
			}
			file, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, img); err != nil {
				t.Fatal(err)
			}
			file.Close()
		}
	}
}

// Panels must hide the text beneath them, and fit whatever the window size.
func TestPanelsInBraille(t *testing.T) {
	w := game.NewWorld()
	w.Rules.Mode = "coop"
	var id int
	for range game.MaxPlayers {
		id, _, _ = w.Join("longnameplayer")
	}
	for range 4 {
		w.Feed = append(w.Feed, game.Notice{Text: "LONGNAMEPLAYER DESTROYED LONGNAMEPLAYER BY SURPRISE"})
	}
	me := w.Find(id)
	screen := func(ui UI) string {
		f := NewFrame(160, 92) // 80x24 less the bottom row
		Render(f, w, me, ui)
		var b strings.Builder
		for i, c := range f.Cells {
			if i%80 == 0 {
				b.WriteByte('\n')
			}
			if c.Ch == 0 {
				c.Ch = ' '
			}
			b.WriteByte(c.Ch)
		}
		return b.String()
	}
	board := screen(UI{Screen: 1, Status: "status line"})
	for _, want := range []string{"FIRST TO 20 KILLS", me.Name + " ", "STATUS LINE"} {
		if !strings.Contains(board, want) {
			t.Errorf("scoreboard lacks %q:%s", want, board)
		}
	}
	for _, line := range strings.Split(board, "\n") {
		if len(line) > 60 && strings.Contains(line[20:60], "DESTROYED") {
			t.Errorf("text shows through: %q", line)
		}
	}
	if !strings.Contains(screen(UI{Screen: 2}), "HIGH SCORES") {
		t.Error("no title on the high scores")
	}
	me.Dead, me.KilledBy = 2, "ROOK"
	if d := screen(UI{}); !strings.Contains(d, "   BACK IN 2   ") {
		t.Errorf("death message is muddled:%s", d)
	}
}

// inside is how much of the way from the eye to p lies within a convex part.
func inside(s Solid, eye, p V3) float64 {
	var mid V3
	for _, v := range s.V {
		for j := range mid {
			mid[j] += v[j] / float64(len(s.V))
		}
	}
	from, to := 0., 1.
	for _, face := range s.F {
		a, b, c := s.V[face[0]], s.V[face[1]], s.V[face[2]]
		var u, w V3
		for j := range u {
			u[j], w[j] = b[j]-a[j], c[j]-a[j]
		}
		n := V3{u[1]*w[2] - u[2]*w[1], u[2]*w[0] - u[0]*w[2], u[0]*w[1] - u[1]*w[0]}
		out := func(q V3) float64 { return n[0]*(q[0]-a[0]) + n[1]*(q[1]-a[1]) + n[2]*(q[2]-a[2]) }
		if out(mid) > 0 {
			n = V3{-n[0], -n[1], -n[2]}
		}
		e, f := out(eye), out(p)
		switch {
		case e > 0 && f > 0:
			return 0
		case e > 0:
			from = max(from, e/(e-f))
		case f > 0:
			to = min(to, e/(e-f))
		}
	}
	return max(0, to-from) * math.Hypot(math.Hypot(p[0]-eye[0], p[1]-eye[1]), p[2]-eye[2])
}

// From every side, no part of a tank may be painted over one that hides it.
func TestTankIsSolid(t *testing.T) {
	for class, m := range tanks {
		for _, dist := range []float64{6, 13, 40} {
			for deg := range 720 {
				s, c := math.Sincos(float64(deg) * math.Pi / 360)
				at := V3{s * dist, eye, c * dist} // the eye, as the tank sees it
				small := deg%2 == 1
				parts := m.parts(-at[2], eye, small)
				for j, late := range parts {
					for i, early := range parts[:j] {
						if len(early.F[0]) == 2 {
							continue // a line hides nothing
						}
						for _, face := range late.F {
							for k := range face {
								a, b := late.V[face[k]], late.V[face[(k+1)%len(face)]]
								for step := range 21 {
									r := float64(step) / 20
									p := V3{a[0] + (b[0]-a[0])*r, a[1] + (b[1]-a[1])*r, a[2] + (b[2]-a[2])*r}
									if in := inside(early, at, p); in > .2 { // less is only the gun touching the turret, seen edge-on
										t.Fatalf("%v, small %v, %v away at %d half degrees: part %d shows through part %d (%.2f deep)", game.Class(class), small, dist, deg, j, i, in)
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

// Wherever the eye is, nothing built may be painted over what stands before it,
// and nothing that it hides may be painted over it.
func TestLevelsArePaintedInOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	f := NewFrame(160, 96)
	for _, a := range game.Arenas {
		w := game.NewWorld()
		if err := w.Change(func(r *game.Rules) { r.Arena = strings.ToLower(a.Name) }); err != nil {
			t.Fatal(err)
		}
		l, wrong, wrongPairs, looked := w.Land, 0, 0, 0
		somewhere := func() (x, y, z float64) { // a place where a tank could be
			for {
				x, z = r.Float64()*300-150, r.Float64()*300-150
				if r.IntN(2) == 0 {
					b := l.Levels[r.IntN(len(l.Levels))]
					x, z = b.X+(r.Float64()*2-1)*b.W, b.Z+(r.Float64()*2-1)*b.D
				}
				y = l.Floor(x, z, []float64{0, 99}[r.IntN(2)])
				if !l.Shut(x, y, z) {
					return x, y, z
				}
			}
		}
		for range 1500 {
			x, y, z := somewhere()
			v := NewView(f, x, y, z, r.Float64()*7)
			all := v.farFirst(builtIn(l))
			at := make([]Solid, len(all))
			for i, b := range all {
				at[i] = Solid{V: b.corners(v), F: b.part.F}
			}
			for range 40 {
				px, py, pz := somewhere()
				p := V3{game.Wrap(px - x), py + 1 - v.y, game.Wrap(pz - z)}
				if math.Hypot(p[0], p[2]) > 120 {
					continue
				}
				turn := v.turn(all, item{at: p})
				far := V3{p[0] * 30, p[1] * 30, p[2] * 30}
				for i, s := range at {
					looked++
					if inside(s, V3{}, p) > .3 && i < turn || inside(s, p, far) > .3 && inside(s, V3{}, p) == 0 && i >= turn {
						wrong++
					}
				}
			}
			for i, s := range at {
				for j := range i { // j is painted first, so it must not hide any of s
					for range 6 {
						face := s.F[r.IntN(len(s.F))]
						p, sum := V3{}, 0.0
						for _, n := range face {
							k := r.Float64()
							sum += k
							for q := range p {
								p[q] += s.V[n][q] * k
							}
						}
						for q := range p {
							p[q] /= sum
						}
						if looked++; inside(at[j], V3{}, p) > .3 {
							wrongPairs++
						}
					}
				}
			}
		}
		// A thing is ordered by its middle, so one that only grazes an edge can be wrong.
		if wrongPairs > 0 || wrong*200000 > looked {
			t.Errorf("%s: %d things and %d levels of %d in the wrong order", a.Name, wrong, wrongPairs, looked)
		}
	}
}

func TestEveryCharacterIsDrawn(t *testing.T) {
	for c := byte(33); c < 127; c++ { // what the admin's say lets through
		if _, ok := glyphs[strings.ToUpper(string(rune(c)))[0]]; !ok {
			t.Errorf("no shape for %c", c)
		}
	}
}

// The smallest usual window shows every key, in the game and before it.
func TestControlsFit(t *testing.T) {
	w := game.NewWorld()
	id, _, _ := w.Join("ann")
	s := w.Snapshot()
	f := NewFrame(160, 92)
	for _, where := range []string{"game", "start"} {
		if where == "game" {
			Render(f, s, s.Find(id), UI{Screen: ControlsScreen})
		} else {
			RenderTitle(f, s, "ANN", UI{Screen: ControlsScreen})
		}
		got := words(f)
		for _, want := range []string{"CONTROLS", "SMOKE", "CHOOSE NEXT TANK", "PING, IN TEAMS", "ESC TWICE", "ESC CLOSES THIS"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in %s", where, want, got)
			}
		}
	}
}

func TestGunFollowsAim(t *testing.T) {
	for class := range tanks {
		m := tanks[class]
		tip := m.gun.V[len(m.gun.V)-1][1]
		if up := m.raised(.5).gun.V[len(m.gun.V)-1][1]; up <= tip+.5 {
			t.Errorf("%d: tip at %.2f, was %.2f", class, up, tip)
		}
		if tanks[class].gun.V[len(m.gun.V)-1][1] != tip {
			t.Error("the shared model changed")
		}
	}
}

func TestLettersDiffer(t *testing.T) {
	seen := map[string]byte{}
	for c, strokes := range glyphs {
		if o, ok := seen[strokes]; ok {
			t.Errorf("%c looks like %c", c, o)
		}
		seen[strokes] = c
	}
}

func TestOwnHighScoreIsWhite(t *testing.T) {
	top := []scores.Entry{{Name: "BOB", Points: 3, Key: "other"}, {Name: "OLDNAME", Points: 2, Key: "mine"}, {Name: "BOB", Points: 1}}
	w := &game.World{}
	for key, row := range map[string]int{"mine": 1, "": 2} {
		f := NewFrame(240, 160)
		highScores(f, w, &game.Tank{Name: "BOB"}, UI{Scores: top, Key: key})
		var white []int
		for _, c := range f.Cells {
			if c.Hue == White && (c.Ch >= '1' && c.Ch <= '3') {
				white = append(white, int(c.Ch-'0'))
			}
		}
		if len(white) != 2 || white[0] != row+1 || white[1] != top[row].Points {
			t.Errorf("key %q: white digits %v", key, white)
		}
	}
}

// count tells how many pixels of a hue there are in part of a frame.
func count(f *Frame, hue, x0, y0, x1, y1 int) (n int) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if p := int(f.Pix[y*f.W+x]); p > hue*Levels && p <= (hue+1)*Levels {
				n++
			}
		}
	}
	return n
}

func TestFriendOrFoe(t *testing.T) {
	me := &game.Tank{ID: 1, Team: 1}
	empty := NewFrame(1000, 620) // the moon and stars are white too
	battlefield(empty, &game.World{Tanks: []*game.Tank{me}}, me)
	for _, c := range []struct{ mine, theirs, hue int }{{1, 2, Red}, {1, 1, White}, {0, 0, Red}} {
		o := &game.Tank{ID: 2, Team: c.theirs, Z: 18, A: 1}
		me.Team = c.mine
		f := NewFrame(1000, 620)
		battlefield(f, &game.World{Tanks: []*game.Tank{me, o}}, me)
		for hue := range 3 {
			if n := count(f, hue, 0, 0, f.W, f.H) - count(empty, hue, 0, 0, f.W, f.H); hue != Green && (n > 500) != (hue == c.hue) {
				t.Errorf("teams %d and %d: %d pixels of hue %d", c.mine, c.theirs, n, hue)
			}
		}
	}
}

func TestTrailAndFlash(t *testing.T) {
	me, o := &game.Tank{ID: 1}, &game.Tank{ID: 2, X: -40, Z: 20, A: math.Pi / 2}
	w := &game.World{Tanks: []*game.Tank{me, o}}
	red := func(gone float64) int {
		o.Shot = game.Shot{X: 0, Y: 1.75, Z: 20, A: math.Pi / 2, Gone: gone, Live: true}
		f := NewFrame(1000, 620)
		battlefield(f, w, me)
		return count(f, Red, 100, 0, 480, f.H)
	}
	if young, old := red(5), red(40); young > 20 || old < 100 {
		t.Errorf("trail of %d pixels at first, %d later", young, old)
	}
	g := game.NewWorld()
	id, _, _ := g.Join("ann")
	g.SetInput(id, game.Input{Fire: true})
	ann := g.Find(id)
	for i, want := range []bool{true, true, false} {
		if g.Step([]float64{.01, .03, .1}[i]); ann.Dead > 0 {
			t.Skip("destroyed meanwhile")
		}
		if _, ok := ann.Fired(); ok != want {
			t.Errorf("step %d: flash %v", i, ok)
		}
	}
	for class := range tanks { // it starts where the gun ends
		for _, rise := range []float64{0, .5} {
			tip := tanks[class].raised(rise).gunLine.V[1]
			if p := tanks[class].flash(rise, 0)[0].V[0]; dist(p, tip) > .3 {
				t.Errorf("%d: flash at %v, gun ends at %v", class, p, tip)
			}
		}
	}
}

func TestFlagTextPulses(t *testing.T) {
	w := game.NewWorld()
	w.Rules.Mode = "ctf"
	me := &game.Tank{ID: 1, Team: 1}
	w.Tanks = []*game.Tank{me}
	w.Flags[1] = game.Flag{Carrier: 1}
	seen := map[int]bool{}
	for _, at := range []float64{.1, .5} {
		w.Time = at
		f := NewFrame(240, 160)
		Render(f, w, me, UI{})
		for _, c := range f.Cells[f.W/2 : f.W] { // the second row of text
			if c.Ch == 'T' {
				seen[c.Hue] = true
				break
			}
		}
	}
	if !seen[White] || !seen[Red] {
		t.Errorf("hues %v", seen)
	}
}
