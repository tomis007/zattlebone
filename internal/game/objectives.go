package game

import "math"

const (
	HillRadius   = 12.0
	BaseRadius   = 6.0
	touchRadius  = 5.0
	flagReturns  = 20.0 // seconds a dropped flag lies about
	captureScore = 3000
	hillScore    = 100 // for each second

	// Contested is the Holder of a hill with both sides on it.
	Contested = 3
)

// Flag belongs to a team. Enemies carry it to their own base to score.
type Flag struct {
	X, Y, Z float64
	Home    bool
	Carrier int     // tank ID, or 0
	Left    float64 // seconds until it goes home by itself
}

// Base is where a team's flag stands.
func Base(team int) (x, z float64) { return 0, float64(3-2*team) * 75 }

func (w *World) resetObjectives() {
	w.Captures, w.Held, w.Holder = [3]int{}, [3]float64{}, 0
	for team := 1; team <= 2; team++ {
		w.returnFlag(team)
	}
}

func (w *World) returnFlag(team int) {
	x, z := Base(team)
	w.Flags[team-1] = Flag{X: x, Y: w.Land.Floor(x, z, 99), Z: z, Home: true}
}

// Carries reports whether this tank has the enemy's flag.
func (w *World) Carries(t *Tank) bool {
	return w.Rules.Mode == "ctf" && t.Team > 0 && w.Flags[2-t.Team].Carrier == t.ID
}

// touches reports whether a tank reaches something lying at a place.
func (t *Tank) touches(x, y, z float64) bool {
	return math.Abs(t.Y-y) < 3 && Dist(t.X, t.Z, x, z) <= touchRadius
}

// stands reports whether a tank is in a circle, and not on a level beneath it.
func (w *World) stands(t *Tank, x, z, r float64) bool {
	return Dist(t.X, t.Z, x, z) < r && math.Abs(t.Y-w.Land.Floor(x, z, 99)) < 3
}

// dropFlag leaves whatever the tank carries where it is.
func (w *World) dropFlag(t *Tank) {
	if !w.Carries(t) {
		return
	}
	w.Flags[2-t.Team] = Flag{X: t.X, Y: w.Land.Floor(t.X, t.Z, t.Y), Z: t.Z, Left: flagReturns}
	w.notify("%s dropped the flag", t.Name)
}

func (w *World) stepObjectives(dt float64) {
	switch w.Rules.Mode {
	case "ctf":
		w.stepFlags(dt)
	case "hill":
		w.stepHill(dt)
	}
}

func (w *World) stepFlags(dt float64) {
	for team := 1; team <= 2; team++ {
		f := &w.Flags[team-1]
		if t := w.Find(f.Carrier); f.Carrier != 0 && t != nil {
			f.X, f.Y, f.Z = t.X, t.Y, t.Z
			if x, z := Base(t.Team); w.stands(t, x, z, BaseRadius) {
				w.Captures[t.Team]++
				t.Captures++
				t.Points += captureScore
				w.returnFlag(team)
				w.notify("%s captured the flag", t.Name)
				if w.checkWin(t); w.Over > 0 {
					return
				}
			}
			continue
		}
		if !f.Home {
			if f.Left -= dt; f.Left <= 0 {
				w.returnFlag(team)
				w.notify("The flag of %s went home", w.Rules.TeamName(team))
			}
		}
		for _, t := range w.Tanks {
			if t.Dead > 0 || !t.touches(f.X, f.Y, f.Z) || t.Team == team && f.Home {
				continue
			}
			if t.Team == team {
				w.returnFlag(team)
				w.notify("%s returned the flag", t.Name)
			} else {
				f.Home, f.Carrier = false, t.ID
				t.Shield = 0 // no taking it in safety
				w.notify("%s took the flag", t.Name)
			}
			break
		}
	}
}

func (w *World) stepHill(dt float64) {
	w.Holder = 0
	for _, t := range w.Tanks {
		if t.Dead <= 0 && w.stands(t, 0, 0, HillRadius) {
			w.Holder |= t.Team // both teams make Contested
		}
	}
	if w.Holder == 0 || w.Holder == Contested {
		return
	}
	before := int(w.Held[w.Holder])
	w.Held[w.Holder] += dt
	if int(w.Held[w.Holder]) == before {
		return
	}
	var holder *Tank
	for _, t := range w.Tanks {
		if t.Dead <= 0 && t.Team == w.Holder && w.stands(t, 0, 0, HillRadius) {
			t.Points += hillScore
			holder = t
		}
	}
	w.checkWin(holder)
}

// attacks reports whether a computer tank goes for the enemy's flag. On each
// side the first does, the second stays to defend, and so on by threes, so that
// one alone always attacks.
func (w *World) attacks(t *Tank) bool {
	place := 0
	for _, o := range w.Tanks {
		if o == t {
			break
		}
		if o.CPU && o.Team == t.Team {
			place++
		}
	}
	return place%3 != 1
}

// errand is where a computer tank should go instead of hunting, if anywhere.
func (w *World) errand(t, target *Tank, d float64) (x, y, z float64, ok bool) {
	if w.Rules.Mode != "ctf" && w.Rules.Mode != "hill" {
		return 0, 0, 0, false
	}
	if w.Carries(t) {
		x, z = Base(t.Team)
		return x, w.Land.Floor(x, z, 99), z, true
	}
	attacker := w.Rules.Mode == "ctf" && w.attacks(t)
	reach := 50.0
	if attacker {
		reach = 22 // it has somewhere to be
	}
	if target != nil && d < reach { // fight what is close and in sight
		_, h := w.trace(t, t.sight(target, math.Atan2(Wrap(target.X-t.X), Wrap(target.Z-t.Z)), d), d)
		if !h.Wall {
			return 0, 0, 0, false
		}
	}
	if w.Rules.Mode == "hill" {
		return 0, w.Land.Floor(0, 0, 99), 0, Dist(t.X, t.Z, 0, 0) > HillRadius*.6
	}
	own, theirs := w.Flags[t.Team-1], w.Flags[2-t.Team]
	if !attacker {
		if !own.Home {
			return own.X, own.Y, own.Z, true
		}
		return own.X, own.Y, own.Z, Dist(t.X, t.Z, own.X, own.Z) > 40
	}
	if own.Carrier != 0 && theirs.Carrier != 0 {
		return own.X, own.Y, own.Z, true // chase the thief
	}
	return theirs.X, theirs.Y, theirs.Z, theirs.Carrier == 0
}
