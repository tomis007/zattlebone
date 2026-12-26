package render

import (
	"math"
	"zattlebone/internal/game"
)

// edge3 is a line drawn on a face, such as a wheel or a window.
type edge3 struct{ a, b V3 }

// at is a point on a face, u along its lower edge and t upwards.
func (s Solid) at(face int, u, t float64) V3 {
	f := s.F[face]
	a, b, c, d := s.V[f[0]], s.V[f[1]], s.V[f[len(f)-1]], s.V[f[len(f)-1]]
	if len(f) == 4 {
		c = s.V[f[2]]
	}
	var p V3
	for i := range p {
		p[i] = (a[i]*(1-u)+b[i]*u)*(1-t) + (d[i]*(1-u)+c[i]*u)*t
	}
	return p
}

func dist(a, b V3) float64 { return math.Hypot(math.Hypot(a[0]-b[0], a[1]-b[1]), a[2]-b[2]) }

// path adds joined lines to a face; p holds pairs of u and t.
func (s *Solid) path(face int, p ...float64) {
	if s.L == nil {
		s.L = map[int][]edge3{}
	}
	for i := 0; i+3 < len(p); i += 2 {
		s.L[face] = append(s.L[face], edge3{s.at(face, p[i], p[i+1]), s.at(face, p[i+2], p[i+3])})
	}
}

func (s *Solid) rect(face int, u0, t0, u1, t1 float64) {
	s.path(face, u0, t0, u1, t0, u1, t1, u0, t1, u0, t0)
}

func (s *Solid) circle(face int, u, t, r float64, n int) {
	ru, rt := r/dist(s.at(face, 0, t), s.at(face, 1, t)), r/dist(s.at(face, u, 0), s.at(face, u, 1))
	var p []float64
	for i := range n + 1 {
		sin, cos := math.Sincos(float64(i) / float64(n) * 2 * math.Pi)
		p = append(p, u+cos*ru, t+sin*rt)
	}
	s.path(face, p...)
}

// detail adds wheels, plates, hatches and lights. The faces of a stack are its
// bottom, then for each layer the back, right, front and left.
func (m *model) detail(wheels int) {
	h := &m.hull
	for _, side := range []int{2, 4} {
		for w := range wheels {
			u := .1 + .8*float64(w)/float64(wheels-1)
			h.circle(side, u, .47, .3, 10)
			h.circle(side, u, .47, .1, 5)
		}
		h.path(side, .02, .92, .98, .92)
		for k := 1; k < 5; k++ { // skirt plates
			h.path(side+4, float64(k)/5, 0, float64(k)/5, 1)
		}
		h.path(side+4, 0, .5, 1, .5)
		m.turret.rect(side, .2, .25, .55, .75)
		m.turret.path(side, .7, 0, .7, 1)
		for _, u := range []float64{.3, .86, .92} {
			m.gun.path(side, u, 0, u, 1)
		}
	}
	h.rect(3, .3, .2, .7, .8)
	h.path(7, 0, .5, 1, .5) // the sloping front
	h.rect(7, .4, .55, .6, .9)
	h.circle(7, .15, .3, .16, 8)
	h.circle(7, .85, .3, .16, 8)
	for k := range 6 { // engine grille
		u := .2 + .12*float64(k)
		h.path(5, u, .2, u, .8)
	}
	h.rect(1, .1, .2, .3, .8)
	h.rect(1, .7, .2, .9, .8)
	m.turret.rect(3, .1, .6, .3, .8)
	m.turret.rect(1, .2, .3, .8, .8)
	for t := range m.top {
		if len(m.top[t].F) > 1 {
			m.top[t].path(3, .33, 0, .33, 1)
			m.top[t].path(3, .67, 0, .67, 1)
			m.top[t].path(3, 0, .5, 1, .5)
		}
	}
}

// drum is a prism with bands around it.
func drum(n int, r0, r1, y0, y1 float64, bands int) Solid {
	s := prism(n, r0, r1, y0, y1)
	for f := range n {
		for b := 1; b < bands; b++ {
			t := float64(b) / float64(bands)
			s.path(f, 0, t, 1, t)
		}
	}
	return s
}

func block(x0, x1, y0, y1, z0, z1 float64) Solid {
	return Solid{V: []V3{{x0, y0, z0}, {x1, y0, z0}, {x1, y0, z1}, {x0, y0, z1}, {x0, y1, z0}, {x1, y1, z0}, {x1, y1, z1}, {x0, y1, z1}},
		F: stack(ring(1, 1, 0, 0, 1), ring(1, 1, 1, 0, 1)).F}
}

var models = func() [8][]Solid {
	cube := box(3, 5.5, 3)
	low := box(3.6, 2.2, 3.6)
	pyramid := []Solid{{V: append(ring(4, 4, 0, -4, 4), V3{0, 8, 0}), F: [][]int{{0, 1, 2, 3}, {0, 1, 4}, {1, 2, 4}, {2, 3, 4}, {3, 0, 4}}}}
	crate := box(1.6, 3, 1.6)
	for f := 1; f <= 4; f++ {
		b := &cube[0] // a bunker, with windows, a door and a parapet
		b.path(f, 0, .9, 1, .9)
		for x := range 4 {
			for y := range 3 {
				if y > 0 || x != 1 && x != 2 {
					b.rect(f, .1+.21*float64(x), .12+.26*float64(y), .24+.21*float64(x), .28+.26*float64(y))
				}
			}
		}
		b.rect(f, .4, 0, .6, .26)
		for y := range 4 { // a wall of blocks
			t, off := float64(y)/4, float64(y%2)/10
			low[0].path(f, 0, t, 1, t)
			for x := range 5 {
				if u := float64(x)/5 + off; u > 0 {
					low[0].path(f, u, t, u, t+.25)
				}
			}
		}
		for y := range 8 { // courses of stone
			t, n := float64(y)/8, 8-y
			pyramid[0].path(f, 0, t, 1, t)
			for x := 1; x < n; x++ {
				u := (float64(x) - float64(y%2)*.4) / float64(n)
				pyramid[0].path(f, u, t, u, min(1, t+.125))
			}
		}
		crate[0].rect(f, .1, .1, .9, .9)
		crate[0].path(f, .1, .1, .9, .9)
	}
	var tower []Solid
	corners := [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
	for l := range 5 {
		y0, y1 := float64(l)*3, float64(l+1)*3
		r0, r1 := 2-y0*.12, 2-y1*.12
		for i, a := range corners {
			b := corners[(i+1)%4]
			for _, e := range [][2]V3{
				{{a[0] * r0, y0, a[1] * r0}, {a[0] * r1, y1, a[1] * r1}},
				{{a[0] * r1, y1, a[1] * r1}, {b[0] * r1, y1, b[1] * r1}},
				{{a[0] * r0, y0, a[1] * r0}, {b[0] * r1, y1, b[1] * r1}},
			} {
				tower = append(tower, Solid{V: e[:], F: [][]int{{0, 1}}})
			}
		}
	}
	return [8][]Solid{
		game.Cube: cube, game.Low: low, game.Pyramid: pyramid, game.Crate: crate, game.Tower: tower,
		game.Silo: {drum(12, 2.6, 2.6, 0, 7, 5), drum(12, 2.6, 1.6, 7, 8.4, 1), drum(12, 1.6, .2, 8.4, 9, 1)},
		game.Dome: {drum(14, 5, 4.7, 0, 1.6, 1), drum(14, 4.7, 3.7, 1.6, 3.4, 1), drum(14, 3.7, 2, 3.4, 4.6, 1), drum(14, 2, .1, 4.6, 5, 1)},
		game.Rock: {prism(7, 3.2, 2.5, 0, 1.6), prism(7, 2.5, .7, 1.6, 3.2)},
	}
}()
