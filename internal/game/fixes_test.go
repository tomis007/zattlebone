package game

import (
	"math"
	"testing"
)

// An enemy behind cover must neither draw the gun away from one in view nor
// give itself away by moving the sights.
func TestGunIgnoresHiddenEnemies(t *testing.T) {
	me, hidden, seen := &Tank{ID: 1}, &Tank{ID: 2, Z: 30}, &Tank{ID: 3, Z: 80, Y: 14}
	w := &World{Tanks: []*Tank{me, hidden, seen}, Obstacles: []Obstacle{{Shape: Low, Z: 20}}}
	if w.SeesTank(me, hidden) || !w.SeesTank(me, seen) {
		t.Fatal("the test is set up wrongly")
	}
	if _, h := w.trace(me, w.aimed(me), 120); h.Tank != seen {
		t.Errorf("aims at %+v, not at the tank in view", h)
	}
	seen.Dead, hidden.Y = 1, -1
	if rise := w.elevation(me); rise != 0 {
		t.Errorf("the gun moved by %.3f for a hidden tank", rise)
	}
}

func TestSkippingEndsTheReplay(t *testing.T) {
	a, b := &Tank{ID: 1}, &Tank{ID: 2, X: 90}
	w := &World{Tanks: []*Tank{a, b}}
	w.destroy(a, source{"B", 2})
	for a.Down < ReplayAfter+.1 {
		w.Step(1. / 30)
	}
	if a.Killer != 2 {
		t.Fatal("no replay to skip")
	}
	w.SetInput(1, Input{Fire: true})
	w.Step(1. / 30)
	if a.Killer != 0 || a.KilledBy != "B" || a.Dead <= 0 {
		t.Errorf("killer %d by %q, dead %.1f", a.Killer, a.KilledBy, a.Dead)
	}
}

func TestCrossingShellsClash(t *testing.T) {
	for i := range 40 {
		from := -10 - float64(i)*.1
		a, b := &Tank{ID: 1, Z: -60, Class: Lancer}, &Tank{ID: 2, X: -60, Class: Lancer}
		w := &World{Tanks: []*Tank{a, b}}
		a.Shot = Shot{Z: from, Y: ShellHeight, Live: true}
		b.Shot = Shot{X: from, Y: ShellHeight, A: math.Pi / 2, Live: true}
		for range 10 {
			w.Step(1. / 30)
		}
		if a.Shot.Live || b.Shot.Live {
			t.Errorf("passed through each other from %.1f", from)
		}
	}
	// One that only comes by later meets nothing.
	a, b := &Tank{ID: 1, Z: -60, Class: Lancer}, &Tank{ID: 2, X: -60, Class: Lancer}
	w := &World{Tanks: []*Tank{a, b}}
	a.Shot = Shot{Z: -10, Y: ShellHeight, Live: true}
	b.Shot = Shot{X: -30, Y: ShellHeight, A: math.Pi / 2, Live: true}
	for range 10 {
		w.Step(1. / 30)
	}
	if !a.Shot.Live || !b.Shot.Live {
		t.Error("shells clashed without meeting")
	}
}

func TestLostMissileHitsThings(t *testing.T) {
	for name, w := range map[string]*World{
		"obstacle": {Obstacles: []Obstacle{{Shape: Cube, Z: 20}}},
		"platform": {Land: &Land{Levels: []Level{{Z: 20, W: 6, D: 6, Top: 5}}}},
	} {
		w.Tanks, w.saucerIn, w.missileIn = []*Tank{{ID: 1, Z: -100}}, 99, 99
		w.Missile = Missile{Live: true, Lost: true, Target: 1, Left: 9}
		for range 60 {
			w.stepEvents(1. / 30)
		}
		if w.Missile.Live || len(w.Bursts) != 1 || w.Missile.Z > 20 {
			t.Errorf("%s: live %v at %.0f, %d bursts", name, w.Missile.Live, w.Missile.Z, len(w.Bursts))
		}
	}
}

// Two tanks that keep laying smoke must not wait for each other for ever.
func TestCPUsDoNotWaitInSmoke(t *testing.T) {
	a, b := &Tank{ID: 1, CPU: true, Team: 1, Z: -10}, &Tank{ID: 2, CPU: true, Team: 2, Z: 10, A: math.Pi}
	w := &World{Tanks: []*Tank{a, b}, Rules: Rules{Mode: "teams", CPU: "normal"}, Smoke: []Cloud{{Age: 1}}}
	if !w.Hidden(a, b) {
		t.Fatal("they see each other")
	}
	if w.think(a, 1./30); a.in.Drive != 1 {
		t.Error("stands still while its target is hidden")
	}
}

func TestSkillFollowsTheAverage(t *testing.T) {
	w := &World{Rules: Rules{CPU: "adaptive"}, Tanks: []*Tank{{Kills: 10}, {}, {CPU: true, Kills: 9}}}
	if got := w.skill(); math.Abs(got-.55) > 1e-9 {
		t.Errorf("skill %.2f", got)
	}
}

func TestSwitchTeam(t *testing.T) {
	w := NewWorld()
	if _, err := w.SwitchTeam("ann"); err == nil {
		t.Error("switched in ffa")
	}
	id, _, _ := w.Join("ann")
	w.Join("bob")
	w.Join("cy")
	w.Change(func(r *Rules) { r.Mode, r.Win = "ctf", 3 })
	ann := w.Find(id)
	from := ann.Team
	to := 3 - from
	ann.Kills = 4
	w.Flags[to-1] = Flag{Carrier: id}
	if _, err := w.SwitchTeam("Ann"); err != nil {
		t.Fatal(err)
	}
	if ann.Team != to || w.Flags[to-1].Carrier != 0 {
		t.Errorf("team %d, flag %+v", ann.Team, w.Flags[to-1])
	}
	if w.TeamKills(from) != 4 || w.TeamKills(to) != 0 {
		t.Errorf("kills %d and %d went along", w.TeamKills(from), w.TeamKills(to))
	}
	if one, two := w.count(1, false)+w.count(1, true), w.count(2, false)+w.count(2, true); one != two {
		t.Errorf("sides of %d and %d", one, two)
	}
	if _, err := w.SwitchTeam("CPU-1"); err == nil {
		t.Error("switched a CPU")
	}
}

func TestNobodyPosesAsCPU(t *testing.T) {
	for in, want := range map[string]string{"cpu-1": "PLAYER", "C P U": "PLAYER", "ann": "ANN", "mycpu": "MYCPU"} {
		if got := CleanName(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

// Fire at the lead mark, and let both keep going.
func TestLeadIsExact(t *testing.T) {
	for _, heading := range []float64{0, .8, 1.6, 2.4, 3.1, -.8, -2.4} {
		for _, dash := range []bool{false, true} {
			me, foe := &Tank{ID: 1, Class: Lancer}, &Tank{ID: 2, Class: Scout, Z: 70, A: heading, used: Input{Drive: 1}}
			if dash {
				foe.Active = 5
			}
			w := &World{Tanks: []*Tank{me, foe}}
			x, _, z := w.Lead(me, foe)
			vx, vz := w.Velocity(foe)
			time := (math.Hypot(x, z) - me.Class.Spec().muzzle) / me.ShellSpeed()
			if off := Dist(foe.X+vx*time, foe.Z+vz*time, x, z); off > .01 {
				t.Errorf("heading %.1f, dash %v: off by %.2f", heading, dash, off)
			}
		}
	}
	// Up a ramp, the mark climbs too.
	w := NewWorld()
	w.setArena(3)
	r := w.Land.Ramps[0]
	foe := &Tank{ID: 2, Class: Scout, X: r.X + r.DX*12, Z: r.Z + r.DZ*12, A: math.Atan2(-r.DX, -r.DZ), used: Input{Drive: 1}}
	foe.Y = w.Land.Floor(foe.X, foe.Z, 1)
	if _, y, _ := w.Lead(&Tank{ID: 1, Class: Lancer, X: foe.X, Z: foe.Z + 60}, foe); y < foe.Y+2 {
		t.Errorf("height %.1f from %.1f", y, foe.Y)
	}
}
