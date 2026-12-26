package render

import (
	"math"
	"slices"
	"zattlebone/internal/game"
)

// barrier is a Heavy's front shield: a curved fence. The Heavy itself sees visor,
// which has no post in the middle, where its sights are.
var barrier, visor = fence(true), fence(false)

func fence(middle bool) (out []Solid) {
	const n, wide, r, low, high = 6, 1.05, 5.2, .4, 3.2
	at := func(i int, y float64) V3 {
		s, c := math.Sincos((float64(i)/n*2 - 1) * wide)
		return V3{s * r, y, c * r}
	}
	add := func(a, b V3) { out = append(out, Solid{V: []V3{a, b}, F: [][]int{{0, 1}}}) }
	for i := range n + 1 {
		if middle || i != n/2 {
			add(at(i, low), at(i, high))
		}
		if i < n {
			add(at(i, low), at(i+1, low))
			add(at(i, high), at(i+1, high))
		}
	}
	return out
}

// smoke draws a cloud as a heap of round puffs, the far ones first.
func (v *View) smoke(c game.Cloud) {
	r := c.Radius()
	type puff struct {
		p    V3
		size float64
	}
	var puffs []puff
	for i := range 11 {
		s, co := math.Sincos(float64(i)*2.4 + c.X)
		out := r * .7 * math.Sqrt(float64(i)/10)
		p := v.cam(V3{game.Wrap(c.X-v.x) + s*out, c.Y - v.y + 1.2 + float64(i*5%7)*.55 + c.Age*.1, game.Wrap(c.Z-v.z) + co*out})
		if size := r * .42; p[2] > size { // not from inside it
			puffs = append(puffs, puff{p, size})
		}
	}
	slices.SortFunc(puffs, func(a, b puff) int {
		if a.p[2] > b.p[2] {
			return -1
		}
		return 1
	})
	const n = 12
	for _, q := range puffs {
		mid, r := v.project(q.p), q.size*v.focal/q.p[2]
		P := make([]Pt, n)
		for i := range P {
			s, c := math.Sincos(float64(i) / n * 2 * math.Pi)
			P[i] = Pt{mid.X + c*r, mid.Y + s*r}
		}
		v.f.fill(P, 1)
		for i := range P {
			v.f.Line(P[i].X, P[i].Y, P[(i+1)%n].X, P[(i+1)%n].Y, Green, .5)
		}
	}
}

// haze is the view from inside a cloud: wisps drifting by.
func (v *View) haze(now float64) {
	W, H := float64(v.f.W), float64(v.f.H)
	for i := range 9 {
		x := math.Mod(float64(i)*.618+now*.02*float64(1+i%3), 1.2) * W
		y, wide := H*(.2+float64(i*4%9)*.075), W*(.12+float64(i%4)*.03)
		px, py := x-wide, y
		for j := 1; j <= 12; j++ {
			s := math.Sin(float64(j)*.9 + float64(i) + now*.5)
			qx, qy := x-wide+wide*float64(j)/6, y+s*H*.012
			v.f.Line(px, py, qx, qy, Green, .5)
			px, py = qx, qy
		}
	}
}

// ping is a pole with the name of whoever set it.
func (v *View) ping(p game.Ping) {
	at := V3{game.Wrap(p.X - v.x), p.Y - v.y, game.Wrap(p.Z - v.z)}
	top := at
	top[1] += 6
	v.seg(v.cam(at), v.cam(top), White, 1)
	v.Name(p.X, p.Y+3, p.Z, p.Name, White)
}

// hitMarker is a cross on the sights, open in the middle.
func hitMarker(f *Frame, v *View, me *game.Tank) {
	H, x := float64(f.H), float64(f.W)/2
	mid := math.Max(H*.33, math.Min(H*.75, v.horizon-me.Rise*v.focal))
	hue := White
	if me.MarkKill {
		hue = Red
	}
	for _, sx := range []float64{-1, 1} {
		for _, sy := range []float64{-1, 1} {
			f.Line(x+sx*H*.02, mid+sy*H*.02, x+sx*H*.05, mid+sy*H*.05, hue, 1)
		}
	}
}
