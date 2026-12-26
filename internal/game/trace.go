package game

import "math"

// Hit is what a shell met, if anything.
type Hit struct {
	Tank            *Tank
	Wall            bool
	Saucer, Missile bool
}

// maybe is something a shell could meet, and between which distances along its
// path. Only there is it worth a closer look.
type maybe struct {
	from, to float64
	level    *Level // or
	ramp     *Ramp  // or
	obstacle *Obstacle
	tank     *Tank
}

// path is a straight line over the wrapping field.
type path struct{ x, z, s, c, half float64 } // from its middle

// near gives the part of the path within r of a place.
func (l path) near(x, z, r float64) (from, to float64, ok bool) {
	if l.half+r > arena/2-1 {
		return 0, 2 * l.half, true // it could come round the other way
	}
	ox, oz := Wrap(x-l.x), Wrap(z-l.z)
	aside := ox*l.c - oz*l.s
	if math.Abs(aside) > r {
		return 0, 0, false
	}
	along, h := l.half+ox*l.s+oz*l.c, math.Sqrt(math.Max(0, r*r-aside*aside)) // ARM may round to just below 0
	return along - h, along + h, along+h >= 0 && along-h <= 2*l.half
}

// within gives the part of the path inside a rectangle of these half sizes.
func (l path) within(x, z, w, d float64) (from, to float64, ok bool) {
	w, d = w+.05, d+.05
	if l.half+math.Max(w, d) > arena/2-1 {
		return 0, 2 * l.half, true
	}
	from, to = 0, 2*l.half
	for _, a := range [2][3]float64{{Wrap(x - l.x), l.s, w}, {Wrap(z - l.z), l.c, d}} {
		mid, dir, half := a[0], a[1], a[2]
		if math.Abs(dir) < 1e-9 {
			if math.Abs(mid) > half {
				return 0, 0, false
			}
			continue
		}
		p, q := l.half+(mid-half)/dir, l.half+(mid+half)/dir
		from, to = math.Max(from, math.Min(p, q)), math.Min(to, math.Max(p, q))
	}
	return from, to, from <= to
}

// trace follows a shell and reports the first thing it meets.
func (w *World) trace(owner *Tank, p Shot, length float64) (Shot, Hit) {
	s, c := math.Sincos(p.A)
	line := path{p.X + s*length/2, p.Z + c*length/2, s, c, length / 2}
	var roomW, roomT [48]maybe
	walls, tanks := roomW[:0], roomT[:0]
	if w.Land != nil {
		for i := range w.Land.Levels {
			v := &w.Land.Levels[i]
			if from, to, ok := line.within(v.X, v.Z, v.W, v.D); ok {
				walls = append(walls, maybe{from: from, to: to, level: v})
			}
		}
		for i := range w.Land.Ramps {
			r := &w.Land.Ramps[i]
			const l = RampLength / 2
			if from, to, ok := line.within(r.X+r.DX*l, r.Z+r.DZ*l, math.Abs(r.DX)*l+math.Abs(r.DZ)*RampWidth, math.Abs(r.DZ)*l+math.Abs(r.DX)*RampWidth); ok {
				walls = append(walls, maybe{from: from, to: to, ramp: r})
			}
		}
	}
	for i := range w.Obstacles {
		o := &w.Obstacles[i]
		if from, to, ok := line.near(o.X, o.Z, o.Shape.size().half*math.Sqrt2+.25); ok {
			walls = append(walls, maybe{from: from, to: to, obstacle: o})
		}
	}
	for _, t := range w.Tanks {
		if t != owner && t.Dead <= 0 {
			if from, to, ok := line.near(t.X, t.Z, t.Class.Spec().Radius); ok {
				tanks = append(tanks, maybe{from: from, to: to, tank: t})
			}
		}
	}

	const slack = .01 // for rounding
	at := 0.0
	for left := length; left > 0; left -= .25 {
		d := math.Min(.25, left)
		at += d
		p.X, p.Z, p.Y, p.Gone = Wrap(p.X+s*d), Wrap(p.Z+c*d), p.Y+p.Rise*d, p.Gone+d
		if w.Land != nil && p.Y < w.Land.peak && w.Land.buried(p.X, p.Y, p.Z) {
			return p, Hit{Wall: true}
		}
		for i := range walls {
			m := &walls[i]
			if at < m.from-slack || at > m.to+slack {
				continue
			}
			if m.level != nil && m.level.solid(p.X, p.Y, p.Z) || m.ramp != nil && m.ramp.solid(p.X, p.Y, p.Z) ||
				m.obstacle != nil && m.obstacle.covers(p.X, p.Y, p.Z) {
				return p, Hit{Wall: true}
			}
		}
		for i := range tanks {
			m := &tanks[i]
			if t := m.tank; at >= m.from-slack && at <= m.to+slack && p.Y > t.Y-.6 && p.Y < t.Y+3.4 && Dist(t.X, t.Z, p.X, p.Z) < t.Class.Spec().Radius {
				return p, Hit{Tank: t}
			}
		}
		if w.Saucer.Live && math.Abs(p.Y-w.Saucer.Y-1.7) < 2.2 && Dist(w.Saucer.X, w.Saucer.Z, p.X, p.Z) < 3 {
			return p, Hit{Saucer: true}
		}
		if m := &w.Missile; m.Live && math.Abs(p.Y-m.Floor-m.Y-1) < 2.1 && Dist(m.X, m.Z, p.X, p.Z) < MissileRadius {
			return p, Hit{Missile: true}
		}
	}
	return p, Hit{}
}

const eyes = 2.0 // height of a tank's window

// Sees reports whether nothing solid stands between a tank and a point.
func (w *World) Sees(t *Tank, x, y, z float64) bool {
	d := Dist(x, z, t.X, t.Z)
	if d < 1 {
		return true
	}
	bare := World{Land: w.Land, Obstacles: w.Obstacles}
	_, h := bare.trace(nil, Shot{X: t.X, Y: t.Y + eyes, Z: t.Z, A: math.Atan2(Wrap(x-t.X), Wrap(z-t.Z)), Rise: (y - t.Y - eyes) / d}, d)
	return !h.Wall
}

// SeesTank reports whether any good part of another tank is in view.
func (w *World) SeesTank(t, o *Tank) bool {
	if w.Hidden(t, o) {
		return false
	}
	if w.Sees(t, o.X, o.Y+2.2, o.Z) {
		return true
	}
	a := math.Atan2(Wrap(o.X-t.X), Wrap(o.Z-t.Z))
	s, c := math.Sincos(a)
	return w.Sees(t, o.X+c*2, o.Y+1.2, o.Z-s*2) || w.Sees(t, o.X-c*2, o.Y+1.2, o.Z+s*2)
}
