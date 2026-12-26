package render

import (
	"math"
	"zattlebone/internal/game"
)

// model is a tank's shape. The turret's front slopes, and the gun starts on it.
type model struct {
	hull, turret, gun, gunLine Solid
	top                        []Solid                 // what stands on the turret, highest first
	front                      func(y float64) float64 // how far forward the turret's front is at a height
	roof                       float64                 // height of the turret
}

// parts lists a tank's parts in painting order, so that each hides what is
// behind it. away is how far the tank's middle lies from the eye, measured
// along the tank's heading, and eye how high that is above the tank's foot. Small tanks get a plain gun line and nothing on top.
func (m model) parts(away, eye float64, small bool) []Solid {
	gun, top := m.gun, m.top
	if small {
		gun, top = m.gunLine, nil
	}
	// The plane of the turret's front parts it from the gun, and the roof parts
	// both from what stands on it. Whatever is on the eye's side comes last.
	body := []Solid{m.turret, gun}
	if away > -m.front(eye) {
		body = []Solid{gun, m.turret}
	}
	parts := []Solid{m.hull}
	if eye < m.roof {
		return append(append(parts, top...), body...)
	}
	return append(append(parts, body...), top...)
}

// raised is the model with its gun pointing up by rise for each unit of its
// length, or down as far as the hull lets it.
func (m model) raised(rise float64) model {
	if math.Abs(rise) < .01 {
		return m
	}
	rise = math.Max(-.12, math.Min(.7, rise))
	base := m.gunLine.V[0][2]
	lift := func(p V3) V3 { return V3{p[0], p[1] + (p[2]-base)*rise, p[2]} }
	for _, s := range []*Solid{&m.gun, &m.gunLine} { // copies: the model is shared
		vs := make([]V3, len(s.V))
		for i, p := range s.V {
			vs[i] = lift(p)
		}
		ls := make(map[int][]edge3, len(s.L))
		for face, lines := range s.L {
			for _, l := range lines {
				ls[face] = append(ls[face], edge3{lift(l.a), lift(l.b)})
			}
		}
		s.V, s.L = vs, ls
	}
	return m
}

// flash is the fire at the tip of the gun, some seconds after a shot.
func (m model) flash(rise, ago float64) (out []Solid) {
	tip := m.raised(rise).gunLine.V[1]
	size := .5 + 1.1*ago/game.FlashTime
	for i := range 8 {
		s, c := math.Sincos(float64(i) * math.Pi / 4)
		long := size * (1 - .4*float64(i%2))
		out = append(out, Solid{V: []V3{
			{tip[0] + s*size*.25, tip[1] + c*size*.25, tip[2] + .1},
			{tip[0] + s*long, tip[1] + c*long, tip[2] + size*.6},
		}, F: [][]int{{0, 1}}})
	}
	return out
}

// taper is a ring whose sides close in by slope towards the front. Rings with
// the same slope have flat faces between them.
func taper(w, slope, y, z0, z1 float64) []V3 { return ring(w, w-slope*(z1-z0), y, z0, z1) }

// build joins a turret with these bottom and top rings to a gun of half width w
// between two heights.
func build(hull Solid, bottom, roof []V3, w, low, high, length float64, top ...Solid) model {
	front := func(y float64) float64 {
		return bottom[2][2] + (y-bottom[2][1])*(roof[2][2]-bottom[2][2])/(roof[2][1]-bottom[2][1])
	}
	mid := (low + high) / 2
	return model{hull, stack(bottom, roof),
		stack(ring(w, w, low, front(low), length), ring(w, w, high, front(high), length)),
		Solid{V: []V3{{0, mid, front(mid)}, {0, mid, length}}, F: [][]int{{0, 1}}},
		top, front, roof[0][1]}
}

func aerial(x, y0, z0, y1, z1 float64) Solid {
	return Solid{V: []V3{{x, y0, z0}, {x, y1, z1}}, F: [][]int{{0, 1}}}
}

var tanks = [...]model{
	game.Standard: build(stack(ring(1.5, 1.5, 0, -2.3, 2.5), ring(2, 2, .75, -3, 3.4), ring(1.5, 1.5, 1.3, -2.5, 2.1)),
		taper(1.15, .05, 1.3, -2, 1), taper(.75, .05, 2.2, -1.6, -.5), .13, 1.55, 1.85, 4.8,
		stack(ring(.65, .65, 2.75, -1.4, -1.2), ring(.65, .65, 3.2, -1.4, -1.2)), aerial(0, 2.2, -1.3, 2.75, -1.3)),
	game.Scout: build(stack(taper(1, .1, .15, -1.9, 2.1), taper(1.35, .1, .6, -2.3, 3), taper(1.05, .1, 1.05, -1.9, 1.5)),
		taper(.7, .08, 1.05, -1.3, .6), taper(.45, .08, 1.7, -1, -.2), .08, 1.25, 1.42, 3.1,
		aerial(-.3, 1.7, -.9, 3.5, -1.3)),
	game.Heavy: build(stack(ring(2.1, 2.1, 0, -2.9, 2.9), ring(2.7, 2.7, .9, -3.5, 3.8), ring(2.2, 2.2, 1.75, -3.1, 2.7)),
		taper(1.7, .03, 1.75, -2.3, 1.5), taper(1.3, .03, 2.95, -1.9, .5), .24, 2.05, 2.55, 4.7,
		stack(ring(.45, .45, 2.95, -1.5, -.7), ring(.45, .45, 3.35, -1.5, -.7))),
	game.Lancer: build(stack(ring(1.2, 1.2, 0, -3.3, 2.6), ring(1.6, 1.6, .6, -3.9, 3.3), ring(1.2, 1.2, 1.05, -3.5, 1.9)),
		taper(1.05, .125, 1.05, -3, -.2), taper(.7, .125, 1.8, -2.7, -1.2), .1, 1.3, 1.52, 6.4,
		aerial(.4, 1.8, -2.5, 2.9, -2.7), aerial(-.4, 1.8, -2.5, 2.9, -2.7)),
}

func init() {
	for class, wheels := range map[game.Class]int{game.Standard: 6, game.Scout: 4, game.Heavy: 7, game.Lancer: 7} {
		tanks[class].detail(wheels)
	}
}
