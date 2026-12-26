package game

import (
	"math"
	"math/rand/v2"
)

// brain is what a computer tank remembers between steps.
type brain struct {
	evade float64 // seconds left of backing away from an obstacle
	side  int     // which way it goes round obstacles
	aim   float64 // how long it has had a clear shot
	react float64 // how long it needs before firing
	round float64 // seconds left of moving on for a better view
	miss  float64 // how far off its next shot is aimed, as an angle

	plan       float64 // seconds until it looks for a way again
	wayX, wayZ float64 // where it is driving
}

// think sets the input of a computer tank. It plays by the same rules as
// people in the same tank, with human-like reaction times and imperfect aim.
func (w *World) think(t *Tank, dt float64) {
	b := &t.brain
	if b.react == 0 {
		skill := w.skill()
		b.react = 2.4 - 1.7*skill + rand.Float64()*(2-1.2*skill)
		b.miss = rand.NormFloat64() * (.065 - .05*skill)
	}
	t.in = Input{Drive: 1}

	if t.Blocked && b.evade <= .7 {
		b.evade, b.side = 1.7, 1-2*rand.IntN(2)
	}
	if b.evade > 0 {
		b.evade -= dt
		if b.evade > .7 {
			t.in = Input{Drive: -1, Turn: b.side}
		}
		return
	}

	var target *Tank
	best, d := math.Inf(1), math.Inf(1)
	for _, o := range w.Tanks {
		if Hostile(t, o) && o.Dead <= 0 {
			od := Dist(o.X, o.Z, t.X, t.Z)
			score := od
			if o.CPU { // do not ignore a person across the field to duel another CPU
				score += 75
			}
			if score < best {
				target, best, d = o, score, od
			}
		}
	}
	if x, y, z, ok := w.errand(t, target, d); ok {
		off := math.Remainder(w.route(t, x, z, y, dt)-t.A, 2*math.Pi)
		if off > .03 {
			t.in.Turn = 1
		} else if off < -.03 {
			t.in.Turn = -1
		}
		if math.Abs(off) > w.sharpest(t) {
			t.in.Drive = 0
		}
		if !w.Locked(t) {
			b.aim = math.Max(0, b.aim-dt)
		} else if b.aim += dt; b.aim > b.react/2 {
			t.in.Fire = true
			b.aim, b.react = 0, 0
		}
		return
	}
	if target == nil {
		b.aim = 0
		return
	}

	// Aim a little ahead of a moving target, but not perfectly.
	spec := t.Class.Spec()
	stay := spec.Range * .27 // how close it likes to be
	lead := d / spec.Shell * .6 * target.speed()
	s, c := math.Sincos(target.A)
	dx, dz := Wrap(target.X+s*lead-t.X), Wrap(target.Z+c*lead-t.Z)
	bearing := math.Atan2(dx, dz)
	_, sight := w.trace(t, t.sight(target, bearing, d), d)
	friend := sight.Tank != nil && !Hostile(t, sight.Tank)
	clear := !sight.Wall && !friend && !w.Hidden(t, target) // waiting for smoke to lift can take for ever
	off := math.Remainder(bearing+b.miss-t.A, 2*math.Pi)
	narrow := !w.open(t, bearing, math.Min(d, 16)) // can shoot past, not drive past
	b.round -= dt
	round := !clear || b.round > 0 || narrow && d > 60
	if round {
		// Something is in the way: drive round it instead of aiming.
		off = math.Remainder(w.route(t, target.X, target.Z, target.Y, dt)-t.A, 2*math.Pi)
	}
	if off > .03 {
		t.in.Turn = 1
	} else if off < -.03 {
		t.in.Turn = -1
	}

	switch {
	case math.Abs(off) > w.sharpest(t):
		t.in.Drive = 0
	case round:
		// keep going until there is a clear shot
	case d < stay/2:
		t.in.Drive = -1
	case d < stay || narrow:
		t.in.Drive = 0
	}

	_, path := w.trace(t, w.aimed(t), d)
	friend = path.Tank != nil && !Hostile(t, path.Tank)
	if !round && path.Wall && math.Abs(off) < .05 {
		b.round, b.react = .7, 0 // the wall is in the line of fire: move on, aim again
	}
	if d < spec.Range*.8 && math.Abs(off) < .05 && !path.Wall && !friend && target.Shield <= 0 && !target.guards(t.A) && !w.Hidden(t, target) {
		if b.aim += dt; b.aim > b.react {
			t.in.Fire = true
			b.aim, b.react = 0, 0
		}
	} else {
		b.aim = math.Max(0, b.aim-dt)
	}
}

// sight is a shell fired straight at a tank, in a direction that may lead it.
func (t *Tank) sight(at *Tank, a, d float64) Shot {
	rise := math.Max(-steepest, math.Min(steepest, t.towards(at.Y+1.5, d)))
	return Shot{X: t.X, Y: t.Y + ShellHeight, Z: t.Z, A: a, Rise: rise}
}

// sharpest is the turn it makes without stopping: less where it could fall.
func (w *World) sharpest(t *Tank) float64 {
	if w.Land != nil && w.Land.built(t.X, t.Z, 8) {
		return .35
	}
	return 1.2
}

// open reports whether a tank could drive straight that way for a distance.
func (w *World) open(t *Tank, a, length float64) bool {
	l := w.Land
	if l == nil {
		l = &Land{obstacles: w.Obstacles}
	}
	s, c := math.Sincos(a)
	_, fell, ok := l.drive(t.X, t.Z, t.Y, t.X+s*length, t.Z+c*length)
	return ok && !fell
}
