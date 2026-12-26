package game

import (
	"math"
	"math/rand/v2"
)

// Ability is what a class can do besides shooting, once in a while.
type Ability int

const (
	Smoke  Ability = iota // a cloud ahead that hides what is behind it
	Dash                  // a burst of speed
	Guard                 // stops shells from the front
	Zoomed                // a closer look, and finer steering
)

func (a Ability) String() string { return [...]string{"Smoke", "Dash", "Front shield", "Zoom"}[a] }

// Help says in a few words what an ability does.
func (a Ability) Help() string {
	return [...]string{"a cloud that hides you", "a burst of speed", "stops shells from the front", "a closer look, and finer aim"}[a]
}

const (
	dashSpeed  = 2.2
	guardWidth = 1.05 // to each side of the front, as an angle
	zoomTurn   = .4
	// Pressing E again ends the zoom, but not at once: where terminals only repeat
	// keys, one held down looks like a second press after about half a second.
	zoomLeast = .6

	SmokeRadius = 8.0
	SmokeLife   = 7.0
	smokeAhead  = 9.0
	smokeHeight = 7.0
)

// Cloud is a puff of smoke. Nothing can be seen through it, but shells pass.
type Cloud struct{ X, Y, Z, Age float64 }

// Radius is how wide it is now: it grows quickly, and shrinks at the end.
func (c Cloud) Radius() float64 {
	return SmokeRadius * math.Max(0, math.Min(1, math.Min(c.Age/.5, (SmokeLife-c.Age)/1)))
}

// Using reports whether this ability is at work now.
func (t *Tank) Using(a Ability) bool {
	return t.Active > 0 && t.Dead <= 0 && t.Class.Spec().Ability == a
}

// guards reports whether the front shield stops something flying that way.
func (t *Tank) guards(heading float64) bool {
	return t.Using(Guard) && math.Abs(math.Remainder(heading+math.Pi-t.A, 2*math.Pi)) < guardWidth
}

// stepAbility starts the ability if the tank asks for it and it is ready.
func (w *World) stepAbility(t *Tank, dt float64) {
	t.Active, t.Cool = math.Max(0, t.Active-dt), math.Max(0, t.Cool-dt)
	if t.again && t.Using(Zoomed) && t.Class.Spec().Lasts-t.Active > zoomLeast {
		t.Active = 0
		return
	}
	if !t.in.Ability || t.Cool > 0 {
		return
	}
	spec := t.Class.Spec()
	if spec.Ability == Dash && w.Carries(t) {
		if !t.used.Ability {
			t.call("No dash with the flag")
		}
		return
	}
	t.Active, t.Cool = spec.Lasts, spec.Cooldown
	if spec.Ability == Smoke {
		s, c := math.Sincos(t.A)
		x, z := Wrap(t.X+s*smokeAhead), Wrap(t.Z+c*smokeAhead)
		w.Smoke = append(w.Smoke, Cloud{X: x, Y: w.Land.Floor(x, z, t.Y), Z: z})
	}
}

// InSmoke reports whether a tank is inside a cloud, from where it sees nobody.
func (w *World) InSmoke(t *Tank) bool { return w.Hidden(t, t) }

// Hidden reports whether smoke keeps two tanks from seeing each other.
func (w *World) Hidden(a, b *Tank) bool { return w.smoked(a.X, a.Y, a.Z, b.X, b.Y, b.Z) }

func (w *World) smoked(ax, ay, az, bx, by, bz float64) bool {
	for _, c := range w.Smoke {
		dx, dz := Wrap(bx-ax), Wrap(bz-az)
		cx, cz := Wrap(c.X-ax), Wrap(c.Z-az)
		along := math.Max(0, math.Min(1, (cx*dx+cz*dz)/math.Max(dx*dx+dz*dz, 1e-9)))
		if math.Hypot(cx-dx*along, cz-dz*along) < c.Radius() && math.Abs(ay+(by-ay)*along-c.Y) < smokeHeight {
			return true
		}
	}
	return false
}

// tactics decides whether a computer tank uses its ability.
func (w *World) tactics(t *Tank) {
	if t.Cool > 0 || w.Rules.CPU == "easy" {
		return
	}
	var foe *Tank
	d := math.Inf(1)
	for _, o := range w.Tanks {
		if od := Dist(o.X, o.Z, t.X, t.Z); Hostile(t, o) && o.Dead <= 0 && od < d {
			foe, d = o, od
		}
	}
	if foe == nil {
		return
	}
	front := func(heading float64) bool {
		return math.Abs(math.Remainder(heading+math.Pi-t.A, 2*math.Pi)) < guardWidth
	}
	switch a := t.Class.Spec().Ability; a {
	case Dash: // to close in, where it cannot fall off anything
		t.in.Ability = d > 60 && t.in.Drive > 0 && t.in.Turn == 0 && t.brain.evade <= 0 && !w.Carries(t) &&
			(w.Land == nil || !w.Land.built(t.X, t.Z, 35)) && w.open(t, t.A, 30)
	case Zoomed: // for a long shot that is nearly lined up
		t.in.Ability = d > 50 && d < t.Class.Spec().Range && t.in.Turn == 0 && !w.Hidden(t, foe) && rand.Float64() < .03
	case Guard, Smoke: // when an enemy takes aim or fires, or a Heavy closes in head-on
		for _, o := range w.Tanks {
			if !Hostile(t, o) || o.Dead > 0 || w.Hidden(t, o) {
				continue
			}
			od := Dist(o.X, o.Z, t.X, t.Z)
			bearing := math.Atan2(Wrap(t.X-o.X), Wrap(t.Z-o.Z))
			aimed := od < 95 && math.Abs(math.Remainder(bearing-o.A, 2*math.Pi)) < .15
			incoming := false
			if s := o.Shot; s.Live {
				sd := Dist(s.X, s.Z, t.X, t.Z)
				sb := math.Atan2(Wrap(t.X-s.X), Wrap(t.Z-s.Z))
				incoming = sd < 60 && math.Abs(math.Remainder(sb-s.A, 2*math.Pi)) < .15 && (a != Guard || front(s.A))
			}
			if incoming && rand.Float64() < .25 || aimed && (a != Guard || front(bearing)) && rand.Float64() < .04 ||
				a == Guard && od < 75 && math.Abs(math.Remainder(bearing+math.Pi-t.A, 2*math.Pi)) < .2 && rand.Float64() < .015 {
				t.in.Ability = true
				return
			}
		}
		if m := w.Missile; a == Guard && m.Live && m.Target == t.ID && Dist(m.X, m.Z, t.X, t.Z) < 45 && front(m.A) {
			t.in.Ability = true
		}
	}
}
