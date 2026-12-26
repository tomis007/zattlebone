package game

import (
	"math"
	"math/rand/v2"
	"slices"
)

// Saucer drifts about harmlessly. It is worth a lot and never shows on radar.
type Saucer struct {
	X, Z, A, Left float64
	Y             float64 // of the ground beneath
	Live          bool
}

// Missile homes in on one player, weaving, and hops over obstacles.
type Missile struct {
	X, Y, Z, A, Left float64 // Y is above Floor
	Floor            float64
	Target           int
	Lost             bool // smoke hid its target, so it flies straight on
	Live             bool
}

const (
	saucerPoints  = 5000
	missilePoints = 2000
	missileSpeed  = 21.5
	MissileRadius = 2.0
)

func between(lo, hi float64) float64 { return lo + rand.Float64()*(hi-lo) }

// stepEvents moves the saucer and missile, and brings in new ones.
func (w *World) stepEvents(dt float64) {
	s := &w.Saucer
	if s.Live {
		sin, cos := math.Sincos(s.A)
		nx, nz := Wrap(s.X+sin*8*dt), Wrap(s.Z+cos*8*dt)
		for _, o := range w.Obstacles {
			if d := Dist(o.X, o.Z, nx, nz); d < 8 && d < Dist(o.X, o.Z, s.X, s.Z) {
				s.A = math.Atan2(Wrap(nx-o.X), Wrap(nz-o.Z)) + between(-.8, .8) // turn away
				nx, nz = s.X, s.Z
				break
			}
		}
		s.X, s.Z = nx, nz
		s.Y += math.Max(-9*dt, math.Min(9*dt, w.Land.roof(nx, nz, 99)-s.Y))
		if s.Left -= dt; s.Left <= 0 {
			s.Live = false
		}
	} else if w.saucerIn -= dt; w.saucerIn <= 0 {
		w.saucerIn = between(35, 60)
		if t := w.anyPlayer(); t != nil {
			a := rand.Float64() * 2 * math.Pi
			*s = Saucer{X: Wrap(t.X + math.Sin(a)*60), Z: Wrap(t.Z + math.Cos(a)*60), A: rand.Float64() * 2 * math.Pi, Left: 25, Live: true}
			s.Y = w.Land.roof(s.X, s.Z, 99)
		}
	}

	m := &w.Missile
	if !m.Live {
		if w.missileIn -= dt; w.missileIn <= 0 {
			w.missileIn = between(40, 70)
			if t := w.missileTarget(); t != nil {
				a := t.A + between(-.4, .4) // comes from ahead, so it can be seen
				*m = Missile{X: Wrap(t.X + math.Sin(a)*110), Z: Wrap(t.Z + math.Cos(a)*110), A: a + math.Pi, Left: 13, Target: t.ID, Live: true}
				m.Floor = w.Land.roof(m.X, m.Z, 99)
			}
		}
		return
	}
	t := w.Find(m.Target)
	if !m.Lost && (t == nil || t.Dead > 0) || m.Left-dt <= 0 {
		m.Left -= dt
		m.Live = false
		w.Bursts = append(w.Bursts, Burst{X: m.X, Y: m.Floor + m.Y + 1, Z: m.Z, Spark: true})
		return
	}
	m.Left -= dt
	if !m.Lost && w.smoked(m.X, m.Floor+m.Y, m.Z, t.X, t.Y, t.Z) {
		m.Lost = true
		t.call("Lost the missile")
	}
	if m.Lost {
		sin, cos := math.Sincos(m.A)
		m.X, m.Z = Wrap(m.X+sin*missileSpeed*dt), Wrap(m.Z+cos*missileSpeed*dt)
		m.Y += math.Max(-22*dt, math.Min(22*dt, -m.Y))
		m.Floor += math.Max(-22*dt, math.Min(22*dt, w.Land.roof(m.X, m.Z, m.Floor+step)-m.Floor))
		y := m.Floor + m.Y + 1
		if w.Land.solid(m.X, y, m.Z) || slices.ContainsFunc(w.Obstacles, func(o Obstacle) bool { return o.covers(m.X, y, m.Z) }) {
			m.Live = false
			w.Bursts = append(w.Bursts, Burst{X: m.X, Y: y, Z: m.Z, Spark: true})
			return
		}
		for _, o := range w.Tanks {
			if o.Dead <= 0 && m.Y < 2 && math.Abs(m.Floor-o.Y) < 3 && o.Shield <= 0 && Dist(o.X, o.Z, m.X, m.Z) < o.Class.Spec().Radius+.6 {
				m.Live = false
				if o.guards(m.A) {
					o.blockShot()
					w.Bursts = append(w.Bursts, Burst{X: m.X, Y: m.Floor + m.Y + 1, Z: m.Z, Spark: true})
					return
				}
				w.strike(o, source{name: "a missile"})
				return
			}
		}
		return
	}
	off := math.Remainder(math.Atan2(Wrap(t.X-m.X), Wrap(t.Z-m.Z))-m.A, 2*math.Pi)
	m.A += math.Max(-1.1*dt, math.Min(1.1*dt, off))
	d := Dist(t.X, t.Z, m.X, m.Z)
	// Weave on the approach, then lock into a straight run for the final lunge.
	weave := math.Sin(w.Time*4) * .6 * math.Max(0, math.Min(1, (d-25)/30))
	sin, cos := math.Sincos(m.A + weave)
	m.X, m.Z = Wrap(m.X+sin*missileSpeed*dt), Wrap(m.Z+cos*missileSpeed*dt)
	high := 0.0
	for _, o := range w.Obstacles {
		// Hop only over what stands between it and the target.
		ox, oz := Wrap(o.X-m.X), Wrap(o.Z-m.Z)
		ux, uz := Wrap(t.X-m.X)/math.Max(d, .1), Wrap(t.Z-m.Z)/math.Max(d, .1)
		along, aside := ox*ux+oz*uz, math.Abs(ox*uz-oz*ux)
		if o.level(t.Y) && along > -3 && along < math.Min(d, 14) && aside < 5.5 {
			high = 9
		}
	}
	m.Y += math.Max(-22*dt, math.Min(22*dt, high-m.Y))
	// It climbs early for hills and walls, but goes under bridges after its target.
	floor := w.Land.roof(m.X, m.Z, t.Y+step)
	for ahead := 3.0; ahead < math.Min(d, 13); ahead += 3 {
		floor = math.Max(floor, w.Land.roof(m.X+Wrap(t.X-m.X)/d*ahead, m.Z+Wrap(t.Z-m.Z)/d*ahead, t.Y+step))
	}
	m.Floor += math.Max(-22*dt, math.Min(22*dt, floor-m.Floor))
	if m.Y < 2 && math.Abs(m.Floor-t.Y) < 3 && t.Shield <= 0 && Dist(t.X, t.Z, m.X, m.Z) < t.Class.Spec().Radius+.6 {
		m.Live = false
		if t.guards(m.A) {
			t.blockShot()
			w.Bursts = append(w.Bursts, Burst{X: m.X, Y: m.Floor + m.Y + 1, Z: m.Z, Spark: true})
			return
		}
		w.strike(t, source{name: "a missile"})
	}
}

// missileTarget picks a live player, favouring whoever is ahead or on a streak.
func (w *World) missileTarget() *Tank {
	var ts []*Tank
	total := 0
	for _, t := range w.Tanks {
		if !t.CPU && t.Dead <= 0 {
			ts = append(ts, t)
			total += 1 + t.Kills + t.Streak*2
		}
	}
	if len(ts) == 0 {
		return nil
	}
	pick := rand.IntN(total)
	for _, t := range ts {
		if pick -= 1 + t.Kills + t.Streak*2; pick < 0 {
			return t
		}
	}
	return ts[0]
}

func (w *World) anyPlayer() *Tank {
	var ts []*Tank
	for _, t := range w.Tanks {
		if !t.CPU && t.Dead <= 0 {
			ts = append(ts, t)
		}
	}
	if len(ts) == 0 {
		return nil
	}
	return ts[rand.IntN(len(ts))]
}
