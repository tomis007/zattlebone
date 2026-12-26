package game

import (
	"math"
	"math/rand/v2"
	"testing"
)

// plainTrace is trace without its shortcuts: it looks at everything at every
// step. Slow, but easy to trust.
func (w *World) plainTrace(owner *Tank, p Shot, length float64) (Shot, Hit) {
	s, c := math.Sincos(p.A)
	// Look only at obstacles beside the path. Long paths may wrap around the
	// arena, so they look at all of them.
	var room [64]Obstacle
	near := room[:0]
	for _, o := range w.Obstacles {
		ox, oz := Wrap(o.X-p.X), Wrap(o.Z-p.Z)
		along := math.Max(0, math.Min(length, ox*s+oz*c))
		if length > arena/2-10 || math.Hypot(ox-s*along, oz-c*along) < 6 {
			near = append(near, o)
		}
	}
	for left := length; left > 0; left -= .25 {
		d := math.Min(.25, left)
		p.X, p.Z, p.Y, p.Gone = Wrap(p.X+s*d), Wrap(p.Z+c*d), p.Y+p.Rise*d, p.Gone+d
		if w.Land.solid(p.X, p.Y, p.Z) {
			return p, Hit{Wall: true}
		}
		for _, o := range near {
			if o.covers(p.X, p.Y, p.Z) {
				return p, Hit{Wall: true}
			}
		}
		for _, t := range w.Tanks {
			if t != owner && t.Dead <= 0 && p.Y > t.Y-.6 && p.Y < t.Y+3.4 && Dist(t.X, t.Z, p.X, p.Z) < t.Class.Spec().Radius {
				return p, Hit{Tank: t}
			}
		}
		if w.Saucer.Live && math.Abs(p.Y-w.Saucer.Y-1.7) < 2.2 && Dist(w.Saucer.X, w.Saucer.Z, p.X, p.Z) < 3 {
			return p, Hit{Saucer: true}
		}
		if m := w.Missile; m.Live && math.Abs(p.Y-m.Floor-m.Y-1) < 2.1 && Dist(m.X, m.Z, p.X, p.Z) < MissileRadius {
			return p, Hit{Missile: true}
		}
	}
	return p, Hit{}
}

func TestTraceShortcuts(t *testing.T) {
	t.Parallel()
	hits := map[string]int{}
	for i := range Arenas {
		w := NewWorld()
		w.setArena(i)
		for range 12000 {
			w.Tanks = w.Tanks[:0]
			for id := range 6 {
				x, z := between(-150, 150), between(-150, 150)
				w.Tanks = append(w.Tanks, &Tank{ID: id, X: x, Z: z, Y: w.Land.Floor(x, z, 99), Class: Classes[id%4], Dead: float64(id / 5)})
			}
			w.Saucer = Saucer{X: between(-150, 150), Z: between(-150, 150), Y: 1, Live: true}
			w.Missile = Missile{X: between(-150, 150), Z: between(-150, 150), Live: true}
			p := Shot{X: between(-150, 150), Z: between(-150, 150), A: between(-4, 4), Rise: between(-.05, .05)}
			if rand.IntN(4) == 0 {
				p.A, p.Rise = float64(rand.IntN(4))*math.Pi/2, 0
			}
			p.Y = w.Land.Floor(p.X, p.Z, 99) + between(.5, 3)
			length := []float64{2.5, 4, 40, 120, 150}[rand.IntN(5)]
			owner := w.Tanks[0]
			a, ha := w.trace(owner, p, length)
			b, hb := w.plainTrace(owner, p, length)
			if a != b || ha != hb {
				t.Fatalf("%s: shot %+v for %.1f\n got %+v %+v\nwant %+v %+v", w.Arena, p, length, a, ha, b, hb)
			}
			switch {
			case hb.Tank != nil:
				hits["tank"]++
			case hb.Wall:
				hits["wall"]++
			case hb.Saucer:
				hits["saucer"]++
			case hb.Missile:
				hits["missile"]++
			default:
				hits["nothing"]++
			}
		}
	}
	if len(hits) != 5 {
		t.Error("not everything was hit:", hits)
	}
}

func TestWallsHideNames(t *testing.T) {
	w := NewWorld()
	w.Land = &Land{Levels: []Level{{X: 0, Z: 20, W: 8, D: 2, Low: 0, Top: 5}}}
	w.Obstacles = nil
	me, foe := &Tank{ID: 1}, &Tank{ID: 2, Z: 40}
	w.Tanks = []*Tank{me, foe}
	if w.SeesTank(me, foe) {
		t.Error("seen through a wall")
	}
	if foe.X = 30; !w.SeesTank(me, foe) {
		t.Error("not seen beside the wall")
	}
	if foe.X, foe.Y = 0, 20; !w.SeesTank(me, foe) {
		t.Error("not seen above the wall")
	}
}

func BenchmarkSightCheck(b *testing.B) {
	w := NewWorld()
	w.setArena(1)
	w.Join("a")
	for b.Loop() {
		w.Locked(w.Tanks[0])
	}
}

func BenchmarkRoute(b *testing.B) {
	m := lands[0].find()
	from, to := m.nearest(-100, -100, 0), m.nearest(40, 40, 0)
	b.ReportAllocs()
	for b.Loop() {
		m.path(from, to)
	}
}
