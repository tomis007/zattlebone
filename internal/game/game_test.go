package game

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// Fire at every kind of obstacle, at many angles and offsets across its
// outline, with a tank behind it.
func TestObstaclesStopShots(t *testing.T) {
	setup := func(m Shape, turn, x float64) (*World, *Tank) {
		me := &Tank{ID: 1, X: x}
		return &World{Obstacles: []Obstacle{{Shape: m, Z: 20, A: turn}}, Tanks: []*Tank{me, {ID: 2, X: x, Z: 32}}}, me
	}
	for name, c := range map[string]struct {
		m    Shape
		half float64
	}{"cube": {Cube, 3}, "low": {Low, 3.6}, "pyramid": {Pyramid, 3.125}} {
		for turn := 0.0; turn < 1.6; turn += .1 {
			reach := c.half * (math.Abs(math.Cos(turn)) + math.Abs(math.Sin(turn)))
			for f := -.95; f <= .95; f += .05 {
				w, me := setup(c.m, turn, f*reach)
				if w.Locked(me) {
					t.Fatalf("%s: sight locks through it at turn %.1f offset %.2f", name, turn, f)
				}
				w.SetInput(1, Input{Fire: true})
				for range 60 {
					w.Step(1. / 30)
				}
				if me.Kills != 0 {
					t.Fatalf("%s: shot passed at turn %.1f offset %.2f", name, turn, f)
				}
			}
			w, me := setup(c.m, turn, reach+.5)
			w.SetInput(1, Input{Fire: true})
			for range 60 {
				w.Step(1. / 30)
			}
			if me.Kills != 1 {
				t.Fatalf("%s: a clear shot past the side missed at turn %.1f", name, turn)
			}
		}
	}
}

func TestDeathAndRespawn(t *testing.T) {
	w := &World{Tanks: []*Tank{{ID: 1, Name: "A"}, {ID: 2, Name: "B", Z: 30}}}
	a, b := w.Tanks[0], w.Tanks[1]
	w.SetInput(1, Input{Fire: true})
	for range 30 {
		w.Step(1. / 30)
	}
	if a.Points != 1000 || b.Deaths != 1 || b.KilledBy != "A" || b.Dead <= 0 {
		t.Fatalf("after hit: %+v", b)
	}
	for range 140 {
		w.Step(1. / 30)
	}
	if b.Dead > 0 || Dist(a.X, a.Z, b.X, b.Z) < 40 {
		t.Fatal("did not come back at a safe distance")
	}
}

// Computer tanks alone must keep fighting and never wedge themselves.
func TestCPUsFight(t *testing.T) {
	t.Parallel()
	w := NewWorld()
	w.Rules.Win = 0
	w.Join("idle")
	kills := 0
	stuck := map[int]float64{}
	for range 30 * 60 * 10 {
		w.Step(1. / 30)
		for _, k := range w.Tanks {
			if k.Blocked {
				if stuck[k.ID] += 1. / 30; stuck[k.ID] > 5 {
					t.Fatalf("%s stuck", k.Name)
				}
			} else {
				stuck[k.ID] = 0
			}
		}
	}
	for _, k := range w.Tanks {
		if k.CPU {
			kills += k.Kills
		}
	}
	t.Logf("%d CPU kills in ten minutes, idle player died %d times", kills, w.Tanks[0].Deaths)
	if kills < 10 {
		t.Error("CPUs hardly ever hit anything")
	}
}

func TestCPUsStartFarAway(t *testing.T) {
	short := 0
	for range 300 {
		w := NewWorld()
		w.Join("a")
		if rand.IntN(2) == 0 {
			w.Join("b")
		}
		w.spawn(w.Tanks[rand.IntN(len(w.Tanks))]) // someone comes back
		for _, a := range w.Tanks {
			for _, b := range w.Tanks {
				d := Dist(a.X, a.Z, b.X, b.Z)
				if a.CPU && !b.CPU && d < cpuDistance {
					if short++; d < 100 {
						t.Fatalf("CPU started %.0f from a player", d)
					}
				}
			}
			for _, o := range w.Obstacles {
				if Dist(a.X, a.Z, o.X, o.Z) < 9 {
					t.Fatal("started inside an obstacle")
				}
			}
		}
	}
	t.Logf("%d starts closer than wanted", short)
}

func TestRound(t *testing.T) {
	w := NewWorld()
	w.Rules.Win = 2
	scores := map[string]int{}
	w.OnResult = func(r Result) { scores[r.Name] = r.Points }
	id, _, _ := w.Join("ann")
	me, cpu := w.Find(id), w.Tanks[1]
	cpu.Class = Standard // one hit
	win := func() {
		cpu.Dead, cpu.Shield = 0, 0
		me.X, me.Z, me.A = 0, 0, 0
		cpu.X, cpu.Z = 0, 5
		me.Y, cpu.Y = 0, 0 // they may have started on hills
		me.Shot = Shot{Live: true}
		w.moveShot(me, 5)
	}
	win()
	if me.Kills != 1 || w.Over > 0 {
		t.Fatalf("first kill: %d %v", me.Kills, w.Over)
	}
	win()
	if w.Winner != "ANN wins" || w.Over <= 0 || scores["ANN"] != 2000 {
		t.Fatalf("no win: %q %v", w.Winner, scores)
	}
	for range int(30*ResultsTime) + 5 {
		w.Step(1. / 30)
	}
	if w.Over > 0 || me.Kills != 0 || me.Points != 0 || me.Dead > 0 {
		t.Fatal("new round did not start clean")
	}
}

func TestTeams(t *testing.T) {
	w := NewWorld()
	w.Rules.Mode = "teams"
	sides := func(want1, want2, cpus int) {
		t.Helper()
		if a, b, c := w.count(1, false), w.count(2, false), len(w.Tanks)-w.Players(); a != want1 || b != want2 || c != cpus {
			t.Fatalf("people %d v %d with %d CPUs, want %d v %d with %d", a, b, c, want1, want2, cpus)
		}
	}
	a, _, _ := w.Join("a")
	sides(1, 0, 3)
	b, _, _ := w.Join("b")
	sides(1, 1, 2)
	w.Join("c")
	w.Join("d")
	w.Join("e")
	sides(3, 2, 1)
	w.Leave(b)
	sides(3, 1, 2)
	me := w.Find(a)
	i := slices.IndexFunc(w.Tanks, func(o *Tank) bool { return o != me && o.Team == me.Team })
	friend := w.Tanks[i]
	me.X, me.Z, me.A, friend.X, friend.Z, friend.Shield = 0, 0, 0, 0, 5, 0
	me.Y, friend.Y = 0, 0 // they may have started on hills
	if w.Locked(me) {
		t.Error("sight locks on a teammate")
	}
	me.Shot = Shot{Live: true}
	w.moveShot(me, 5)
	if friend.Dead > 0 || me.Kills != 0 || me.Shot.Live {
		t.Error("shot a teammate")
	}

	w = NewWorld()
	w.Rules.Mode = "coop"
	w.Join("a")
	w.Join("b")
	sides(2, 0, 3)
}

func TestShield(t *testing.T) {
	w := &World{Tanks: []*Tank{{ID: 1}, {ID: 2, Z: 10, Shield: 1}}}
	a, b := w.Tanks[0], w.Tanks[1]
	a.Shot = Shot{Live: true}
	w.moveShot(a, 10)
	if b.Dead > 0 || a.Shot.Live {
		t.Error("shield did not stop the shell")
	}
	b.in.Fire = true
	w.Step(1. / 30)
	if b.Shield != 0 {
		t.Error("firing should drop the shield")
	}
}

func TestSaucerAndMissile(t *testing.T) {
	setup := func() (*World, *Tank) {
		me := &Tank{ID: 1, Name: "A"}
		return &World{Tanks: []*Tank{me}, events: true, saucerIn: 99, missileIn: 99}, me
	}
	w, me := setup()
	w.Saucer = Saucer{Z: 20, Live: true, Left: 9}
	me.Shot = Shot{Live: true}
	w.moveShot(me, 30)
	if me.Points != saucerPoints || w.Saucer.Live || me.Kills != 0 {
		t.Error("saucer", me.Points)
	}
	w, me = setup()
	w.Missile = Missile{Z: 20, Live: true, Left: 9, Target: 1}
	me.Shot = Shot{Live: true}
	w.moveShot(me, 30)
	if me.Points != missilePoints || w.Missile.Live {
		t.Error("missile", me.Points)
	}
	w, me = setup() // sitting still, it arrives
	w.Missile = Missile{Z: 80, A: math.Pi, Live: true, Left: 12, Target: 1}
	for range 30 * 8 {
		w.Step(1. / 30)
	}
	if me.Deaths != 1 || me.KilledBy != "a missile" {
		t.Error("missile never hit", me.Deaths)
	}
}

// Hiding behind an obstacle must not make a CPU give up.
func TestCPUsGoRoundObstacles(t *testing.T) {
	for i, a := range Arenas {
		t.Run(a.Name, func(t *testing.T) { testHiders(t, i) })
	}
}

func testHiders(t *testing.T, arena int) {
	killed, runs := 0, 40
	for i := range runs {
		w := NewWorld()
		w.setArena(arena)
		w.Rules.CPU, w.events = "hard", false
		o := w.Obstacles[i%len(w.Obstacles)]
		a := float64(i)
		me := &Tank{ID: 1, Name: "A", X: Wrap(o.X + 9*math.Sin(a)), Z: Wrap(o.Z + 9*math.Cos(a))}
		cpu := &Tank{ID: 2, CPU: true, X: Wrap(o.X - 60*math.Sin(a)), Z: Wrap(o.Z - 60*math.Cos(a)), A: a}
		w.Tanks = []*Tank{me, cpu}
		for range 30 * 60 {
			if w.Step(1. / 30); me.Deaths > 0 {
				killed++
				break
			}
		}
	}
	t.Logf("%d of %d hidden players found within a minute", killed, runs)
	if killed < runs*8/10 {
		t.Error("CPUs give up too easily")
	}
}

func TestMissileReachesHiders(t *testing.T) {
	for _, away := range []float64{6.6, 8, 10, 14, 20} {
		hits, runs := 0, 60
		for i := range runs {
			w := NewWorld()
			w.saucerIn, w.missileIn = 999, 999
			o := w.Obstacles[i%len(w.Obstacles)]
			a, b := float64(i), float64(i)*2.4
			me := &Tank{ID: 1, Name: "A", X: Wrap(o.X + away*math.Sin(a)), Z: Wrap(o.Z + away*math.Cos(a))}
			w.Tanks = []*Tank{me}
			w.Missile = Missile{X: Wrap(me.X + 110*math.Sin(b)), Z: Wrap(me.Z + 110*math.Cos(b)), A: b + math.Pi, Left: 12, Target: 1, Live: true}
			for range 30 * 13 {
				w.Step(1. / 30)
			}
			hits += me.Deaths
		}
		t.Logf("%.1f from an obstacle: %d of %d", away, hits, runs)
		if hits < runs/2 { // cover helps, but is not safe
			t.Error("safe from missiles")
		}
	}
}

func TestTapSurvivesUntilStep(t *testing.T) {
	w := &World{Tanks: []*Tank{{ID: 1}}}
	w.SetInput(1, Input{Turn: 1})
	w.SetInput(1, Input{})
	w.Step(1. / 30)
	if w.Tanks[0].A == 0 {
		t.Error("tap lost")
	}
	a := w.Tanks[0].A
	w.SetInput(1, Input{})
	w.Step(1. / 30)
	if w.Tanks[0].A != a {
		t.Error("turn kept going")
	}
}

func TestNothingAfterWinningShot(t *testing.T) {
	w := &World{Rules: Rules{Win: 1}, Tanks: []*Tank{
		{ID: 1, Name: "A"}, {ID: 2, Name: "B", Z: 5}, {ID: 3, Name: "C", X: 80}, {ID: 4, Name: "D", X: 80, Z: 5}}}
	w.SetInput(1, Input{Fire: true})
	w.SetInput(3, Input{Fire: true})
	for range 5 {
		w.Step(1. / 30)
	}
	kills := 0
	for _, k := range w.Tanks {
		kills += k.Kills
		if k.Shot.Live {
			t.Error("shell in the air during the results")
		}
	}
	if kills != 1 || w.Winner == "" {
		t.Errorf("%d kills, winner %q", kills, w.Winner)
	}
}

func TestReleaseCountsAtOnce(t *testing.T) {
	w := &World{Tanks: []*Tank{{ID: 1}}}
	me := w.Tanks[0]
	for range 3 {
		w.SetInput(1, Input{Turn: 1, Drive: 1})
		w.Step(1. / 30)
	}
	if me.yaw < .89 {
		t.Errorf("turning at %.2f after a tenth of a second", me.yaw)
	}
	w.SetInput(1, Input{Turn: 1, Drive: 1})
	w.SetInput(1, Input{}) // let go before the next step
	a, z := me.A, me.Z
	w.Step(1. / 30)
	if me.A != a || me.Z != z {
		t.Error("kept moving after the keys were released")
	}
}

// trace skips far obstacles; it must still hit whatever checking all would.
func TestTraceMissesNoObstacle(t *testing.T) {
	w := NewWorld()
	w.Land = nil
	for range 20000 {
		x, z, a, length := between(-150, 150), between(-150, 150), between(0, 7), between(1, 200)
		_, h := w.trace(nil, Shot{X: x, Y: 3, Z: z, A: a}, length)
		want := false
		s, c := math.Sincos(a)
		px, pz := x, z
		for left := length; left > 0 && !want; left -= .25 {
			d := math.Min(.25, left)
			px, pz = Wrap(px+s*d), Wrap(pz+c*d)
			for _, o := range w.Obstacles {
				want = want || o.covers(px, 3, pz)
			}
		}
		if h.Wall != want {
			t.Fatalf("from %.1f,%.1f heading %.2f for %.1f: hit %v, want %v", x, z, a, length, h.Wall, want)
		}
	}
}
