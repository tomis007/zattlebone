package game

import (
	"math"
	"slices"
	"testing"
)

func TestArenasLeaveRoom(t *testing.T) {
	for _, a := range Arenas {
		for team := range 3 {
			x, z := 0.0, 0.0
			if team > 0 {
				x, z = Base(team)
			}
			for _, o := range a.Obstacles {
				if d := Dist(o.X, o.Z, x, z); d < 18 {
					t.Errorf("%s: an obstacle %.0f from the hill or base %d", a.Name, d, team)
				}
			}
		}
		// Gaps between obstacles are wide enough to drive through, or closed.
		for i, o := range a.Obstacles {
			for _, p := range a.Obstacles[:i] {
				filled := slices.ContainsFunc(a.Obstacles, func(q Obstacle) bool {
					return q != o && q != p && Dist(q.X, q.Z, o.X, o.Z) < 9 && Dist(q.X, q.Z, p.X, p.Z) < 9
				})
				if d := Dist(o.X, o.Z, p.X, p.Z); d > 9 && d < 15 && !filled {
					t.Errorf("%s: a gap of %.0f looks passable but is not", a.Name, d)
				}
			}
		}
	}
}

func TestArenasTakeTurns(t *testing.T) {
	w := NewWorld()
	w.Join("a")
	var seen []string
	for range len(Arenas) {
		seen = append(seen, w.Arena)
		w.newRound()
	}
	for i, a := range Arenas {
		if seen[i] != a.Name {
			t.Errorf("round %d in %s", i, seen[i])
		}
	}
	if err := w.Change(func(r *Rules) { r.Arena = "city" }); err != nil || w.Arena != "City" {
		t.Error(err, w.Arena)
	}
	if w.newRound(); w.Arena != "City" {
		t.Error("a fixed arena changed to", w.Arena)
	}
	if w.Change(func(r *Rules) { r.Arena = "moon" }) == nil {
		t.Error("unknown arena accepted")
	}
}

func duel(mode string) (*World, *Tank, *Tank) {
	w := NewWorld()
	w.Rules.Mode, w.events = mode, false
	a, b := &Tank{ID: 1, Name: "A", Team: 1, X: 100}, &Tank{ID: 2, Name: "B", Team: 2, X: 100, Z: 60}
	w.nextID, w.Tanks = 2, []*Tank{a, b}
	return w, a, b
}

func TestCaptureTheFlag(t *testing.T) {
	w, a, b := duel("ctf")
	w.Rules.Win = 1
	b.X, b.Z = w.Flags[0].X, w.Flags[0].Z // team 2 takes the flag of team 1
	b.Shield = 2
	w.Step(.03)
	if !w.Carries(b) || w.Flags[0].Home || b.Shield > 0 {
		t.Fatal("not taken", w.Flags)
	}
	b.X, b.Z = 50, 50
	w.Step(.03)
	w.destroy(b, source{"A", 1})
	if w.Carries(b) || Dist(w.Flags[0].X, w.Flags[0].Z, 50, 50) > 1 {
		t.Fatal("not dropped", w.Flags)
	}
	a.X, a.Z = 50, 50
	if w.Step(.03); !w.Flags[0].Home {
		t.Fatal("touching did not return it")
	}
	a.X, a.Z = w.Flags[1].X, w.Flags[1].Z
	w.Step(.03)
	a.X, a.Z = Base(1)
	w.Step(.03)
	if w.Captures[1] != 1 || a.Captures != 1 || a.Points != captureScore || w.Winner != "Team 1 wins" || !w.Flags[1].Home {
		t.Errorf("captures %v points %d winner %q", w.Captures, a.Points, w.Winner)
	}
}

func TestFlagGoesHomeByItself(t *testing.T) {
	w, _, b := duel("ctf")
	w.Flags[0] = Flag{X: 20, Z: 20, Carrier: b.ID}
	w.dropFlag(b)
	b.X = -100
	for range int(flagReturns*10) + 2 {
		w.stepObjectives(.1)
	}
	if !w.Flags[0].Home {
		t.Error("still lying there")
	}
}

func TestHoldTheHill(t *testing.T) {
	w, a, b := duel("hill")
	w.Rules.Win = 1 // doubled for no one: seconds
	a.X, a.Z, b.X, b.Z = 0, 0, 8, 0
	w.Step(.5)
	if w.Holder != Contested || w.Held[1] != 0 {
		t.Error("contested hill counted", w.Holder, w.Held)
	}
	b.X = 100
	for range 3 {
		w.Step(.5)
	}
	if w.Winner != "Team 1 wins" || a.Points != hillScore {
		t.Errorf("held %v, points %d, winner %q", w.Held, a.Points, w.Winner)
	}
}

// Computer tanks alone must be able to finish every kind of game, everywhere.
func TestCPUsPlayObjectives(t *testing.T) {
	for _, mode := range []string{"ctf", "hill"} {
		for i, a := range Arenas {
			t.Run(mode+" "+a.Name, func(t *testing.T) {
				t.Parallel()
				w := NewWorld()
				w.Rules = Rules{Mode: mode, CPU: "normal", Arena: a.Name}
				w.setArena(i)
				for j := range 6 {
					w.add("CPU-"+itoa(j), true, 1+j/3)
				}
				taken := 0
				for range 30 * 60 * 8 {
					was := w.Flags
					w.Step(1. / 30)
					for f := range was {
						if was[f].Carrier == 0 && w.Flags[f].Carrier != 0 {
							taken++
						}
					}
				}
				t.Logf("taken %d, captures %v, held %.0f and %.0f, kills %d and %d", taken, w.Captures[1:], w.Held[1], w.Held[2], w.TeamKills(1), w.TeamKills(2))
				if mode == "ctf" && taken < 5 || mode == "hill" && w.Held[1]+w.Held[2] < 60 {
					t.Error("they do not go for the objective")
				}
			})
		}
	}
}

func TestPickups(t *testing.T) {
	w := &World{Tanks: []*Tank{{ID: 1, Name: "A", Z: -30}, {ID: 2, Name: "B"}}}
	a, b := w.Tanks[0], w.Tanks[1]
	w.Pickups, w.pickupIn = []Pickup{{Kind: Armour, Left: 9}, {Kind: Rapid, Z: -30, Left: 9}, {Kind: Radar, X: 90, Z: 90, Left: .01}}, 99
	w.stepPickups(.03)
	if len(w.Pickups) != 0 || b.Boost[Armour] == 0 || a.Boost[Rapid] == 0 || a.Boost[Armour] != 0 {
		t.Fatal(w.Pickups, a.Boost, b.Boost)
	}
	shoot := func() (steps int) {
		w.SetInput(1, Input{Fire: true})
		for w.Step(1. / 30); a.Shot.Live; steps++ {
			w.Step(1. / 30)
		}
		for range 30 {
			w.Step(1. / 30)
		}
		return steps
	}
	quick := shoot()
	if b.Deaths != 0 || b.Boost[Armour] != 0 || a.Kills != 0 || a.Hits != 1 {
		t.Error("armour did not stop one hit")
	}
	a.Boost[Rapid] = 0
	if slow := shoot(); b.Deaths != 1 || a.Kills != 1 || slow <= quick {
		t.Errorf("second hit: deaths %d; %d steps against %d with rapid fire", b.Deaths, slow, quick)
	}
	w = NewWorld()
	w.Join("a")
	for range 30 * 60 {
		w.Step(1. / 30)
		for _, p := range w.Pickups {
			for _, o := range w.Obstacles {
				if Dist(p.X, p.Z, o.X, o.Z) < pickupRoom {
					t.Fatal("pickup beside an obstacle")
				}
			}
		}
	}
}

// A replay shows the killer firing, and nobody waits longer for skipping it.
func TestReplay(t *testing.T) {
	setup := func() (*World, *Tank, *Tank) {
		w := NewWorld()
		w.events = false
		a, b := &Tank{ID: 1, Name: "A", X: 60, Z: 100}, &Tank{ID: 2, Name: "B", X: 60, Z: 130}
		w.nextID, w.Obstacles, w.Land, w.Tanks = 2, nil, nil, []*Tank{a, b}
		for range 150 {
			w.Step(1. / 30)
		}
		w.SetInput(1, Input{Fire: true})
		for b.Dead <= 0 {
			w.Step(1. / 30)
		}
		return w, a, b
	}
	w, _, b := setup()
	died, fired := w.Time, false
	for b.Dead > 0 {
		s := w.Snapshot()
		if v := s.Find(2); v.Dead > 0 && v.Down > ReplayAfter {
			if s.Past == nil || math.Abs(s.Time-s.Past.Time-ReplayDelay) > .1 {
				t.Fatal("no replay, or the wrong moment")
			}
			fired = fired || s.Past.Find(1).Shot.Live && s.Past.Find(2).Dead <= 0
		}
		w.Step(1. / 30)
	}
	if took := w.Time - died; !fired || math.Abs(took-replayEnds) > .1 {
		t.Errorf("shot seen: %v, back after %.1f", fired, took)
	}
	w, _, b = setup()
	died = w.Time
	for i := 0; b.Dead > 0; i++ {
		w.SetInput(2, Input{Fire: i%10 < 5}) // tapping
		w.Step(1. / 30)
	}
	if took := w.Time - died; math.Abs(took-respawnIn) > .1 {
		t.Errorf("back after %.1f when skipping", took)
	}
}

func TestResultsCountOnce(t *testing.T) {
	w, n, won := NewWorld(), 0, 0
	w.Rules.Win, w.events = 1, false
	w.OnResult = func(r Result) {
		n++
		if r.Won {
			won++
		}
		if r.Key != "k" {
			t.Error("key", r.Key)
		}
	}
	id, _, _ := w.JoinAs("a", "k", Standard)
	a := w.Find(id)
	a.Kills, a.Points = 1, 1000
	w.checkWin(a)
	w.RecordScores()
	w.Leave(id)
	if n != 1 || won != 1 {
		t.Errorf("recorded %d times, %d wins", n, won)
	}
}

func TestChangeMode(t *testing.T) {
	w := NewWorld()
	for _, n := range []string{"a", "b", "c"} {
		w.Join(n)
	}
	for _, m := range append(Modes, "ffa") {
		if err := w.Change(func(r *Rules) { r.Mode, r.Win = m, DefaultWin(m) }); err != nil {
			t.Fatal(err)
		}
		one, two := w.count(1, false), w.count(2, false)
		if w.Players() != 3 || m == "ffa" && one+two > 0 || m == "ctf" && one-two != 1 || m == "coop" && one != 3 {
			t.Errorf("%s: %d people, sides %d and %d", m, w.Players(), one, two)
		}
		for range 60 {
			w.Step(1. / 30)
		}
	}
	if w.Change(func(r *Rules) { r.Mode = "chess" }) == nil || w.Rules.Mode != "ffa" {
		t.Error("unknown mode accepted")
	}
}
