package render

import (
	"math"
	"sync"
	"zattlebone/internal/game"
)

// built is a level or a ramp, ready to draw.
type built struct {
	x, z  float64
	part  Solid
	level game.Level // or
	ramp  *game.Ramp
	arc   arc // as seen from the eye
}

var (
	builtMu sync.Mutex
	builtOn = map[*game.Land][]built{}
)

// builtIn makes the shapes of an arena once; there are only a few arenas.
func builtIn(l *game.Land) []built {
	builtMu.Lock()
	defer builtMu.Unlock()
	if out, ok := builtOn[l]; ok || l == nil {
		return out
	}
	var out []built
	for _, v := range l.Levels {
		b := block(-v.W, v.W, v.Low, v.Top, -v.D, v.D)
		for f := 1; f <= 4; f++ {
			long := v.W
			if f%2 == 0 {
				long = v.D
			}
			n := max(2, int(long/2.5))
			if v.Top-v.Low > 1 {
				b.path(f, 0, .82, 1, .82)
			}
			for k := 1; k < n; k++ {
				u := float64(k) / float64(n)
				b.path(f, u, 0, u, .82)
			}
		}
		b.rect(5, .6/v.W, .6/v.D, 1-.6/v.W, 1-.6/v.D)
		out = append(out, built{x: v.X, z: v.Z, part: b, level: v})
	}
	for _, r := range l.Ramps {
		p := func(along, aside, y float64) V3 {
			return V3{r.DX*along + r.DZ*aside, y, r.DZ*along - r.DX*aside}
		}
		const w, long = game.RampWidth, game.RampLength
		s := Solid{V: []V3{p(0, -w, 0), p(0, w, 0), p(0, w, r.Top), p(0, -w, r.Top), p(long, -w, 0), p(long, w, 0)},
			F: [][]int{{0, 1, 2, 3}, {4, 5, 2, 3}, {0, 4, 3}, {1, 5, 2}, {0, 1, 5, 4}}}
		for k := 1; k < 8; k++ {
			s.path(1, 0, float64(k)/8, 1, float64(k)/8)
		}
		out = append(out, built{x: r.X, z: r.Z, part: s, ramp: &r})
	}
	builtOn[l] = out
	return out
}

// behind decides the painting order between something built and other things. It
// looks for a side of the shape that all the points lie beyond, as far as
// possible: if the eye is beyond it too, they are in front. If another side, that
// they are clear of by more than a margin, says the opposite, then no sight line
// meets both. Points are relative to the eye.
func (b built) behind(v *View, clear float64, pts ...V3) bool {
	best, front := math.Inf(-1), false
	hidden := false
	side := func(f func(p V3) float64) {
		least := math.Inf(1)
		for _, p := range pts {
			least = math.Min(least, f(p))
		}
		hidden = hidden || least > clear && f(V3{}) <= 0
		if least > best {
			best, front = least, f(V3{}) > 0
		}
	}
	cx, cz := game.Wrap(b.x-v.x), game.Wrap(b.z-v.z)
	if r := b.ramp; r != nil {
		along := func(p V3) float64 { return (p[0]-cx)*r.DX + (p[2]-cz)*r.DZ }
		aside := func(p V3) float64 { return (p[0]-cx)*r.DZ - (p[2]-cz)*r.DX }
		slope := r.Top / game.RampLength
		side(func(p V3) float64 { return -along(p) })
		side(func(p V3) float64 { return along(p) - game.RampLength })
		side(func(p V3) float64 { return aside(p) - game.RampWidth })
		side(func(p V3) float64 { return -aside(p) - game.RampWidth })
		side(func(p V3) float64 { return (p[1] + v.y - r.Top + slope*along(p)) / math.Hypot(1, slope) })
		return front && !hidden
	}
	l := b.level
	side(func(p V3) float64 { return p[0] - cx - l.W })
	side(func(p V3) float64 { return cx - l.W - p[0] })
	side(func(p V3) float64 { return p[2] - cz - l.D })
	side(func(p V3) float64 { return cz - l.D - p[2] })
	side(func(p V3) float64 { return p[1] + v.y - l.Top })
	side(func(p V3) float64 { return l.Low - p[1] - v.y })
	return front && !hidden
}

func (b built) corners(v *View) (out []V3) {
	for _, p := range b.part.V {
		out = append(out, V3{game.Wrap(b.x-v.x) + p[0], p[1] - v.y, game.Wrap(b.z-v.z) + p[2]})
	}
	return out
}

// arc is the part of the horizon that a thing covers: a bearing and how far it
// reaches to each side.
type arc struct{ mid, half float64 }

func (a arc) meets(b arc) bool {
	return math.Abs(math.Remainder(a.mid-b.mid, 2*math.Pi)) <= a.half+b.half
}

// span is the arc of something built, given its corners from the eye.
func (b built) span(v *View, corners []V3) arc {
	x, z := game.Wrap(b.x-v.x), game.Wrap(b.z-v.z)
	a := arc{mid: math.Atan2(x, z)}
	in := math.Abs(x) <= b.level.W && math.Abs(z) <= b.level.D
	if r := b.ramp; r != nil {
		along := -x*r.DX - z*r.DZ
		in = along >= 0 && along <= game.RampLength && math.Abs(x*r.DZ-z*r.DX) <= game.RampWidth
		half := game.RampLength / 2 // measure from its middle, not its high edge
		a.mid = math.Atan2(x+r.DX*half, z+r.DZ*half)
	}
	if in {
		return arc{half: math.Pi} // the eye is above or below it
	}
	left, right := 0.0, 0.0
	for _, p := range corners {
		off := math.Remainder(math.Atan2(p[0], p[2])-a.mid, 2*math.Pi)
		left, right = math.Min(left, off), math.Max(right, off)
	}
	return arc{a.mid + (left+right)/2, (right - left) / 2}
}

// farFirst puts what is built in painting order.
func (v *View) farFirst(all []built) []built {
	left := append([]built(nil), all...)
	points := make([][]V3, len(left))
	for i := range left {
		b := &left[i]
		points[i] = b.corners(v)
		b.arc = b.span(v, points[i])
	}
	// before[i] lists what has to be painted ahead of i. Two that lie on
	// opposite sides of the eye are each "in front": they never overlap.
	before := make([][]int, len(left))
	for i := range left {
		for j := range left {
			if i != j && left[i].arc.meets(left[j].arc) && left[j].behind(v, .01, points[i]...) && !left[i].behind(v, .01, points[j]...) {
				before[i] = append(before[i], j)
			}
		}
	}
	var out []built
	done := make([]bool, len(left))
	for range left {
		pick, far := -1, -1.0
		free := false
		for i, b := range left {
			if done[i] {
				continue
			}
			ready := true
			for _, j := range before[i] {
				ready = ready && done[j]
			}
			d := math.Hypot(game.Wrap(b.x-v.x), game.Wrap(b.z-v.z))
			if ready && !free || ready == free && d > far { // the farthest will do if they go round in a circle
				pick, far, free = i, d, ready || free
			}
		}
		done[pick] = true
		out = append(out, left[pick])
	}
	return out
}

// item is something to paint: where it is from the eye, and how.
type item struct {
	d    float64
	at   V3
	low  bool // open ground
	draw func()
	x, z float64    // of the ground's corner, if draw is nil
	h    [4]float64 // and the heights around
}

func (v *View) drawItem(it *item) {
	if it.draw != nil {
		it.draw()
		return
	}
	v.ground(it)
}

const seeGround = 92.0

// cells gives the squares of open ground in view.
func (v *View) cells(l *game.Land, add func(item)) {
	const cell = game.LandCell
	reach := math.Ceil(seeGround / cell)
	x0, z0 := math.Floor(v.x/cell)*cell, math.Floor(v.z/cell)*cell
	for i := -reach; i <= reach; i++ {
		for j := -reach; j <= reach; j++ {
			x, z := x0+i*cell, z0+j*cell
			mx, mz := x+cell/2-v.x, z+cell/2-v.z
			d := math.Hypot(mx, mz)
			if ahead := mx*v.sin + mz*v.cos; d > seeGround || ahead < -cell || math.Abs(mx*v.cos-mz*v.sin) > (ahead+cell*1.5)*v.cx/v.focal+cell {
				continue
			}
			a, b := l.Ground(x, z), l.Ground(x+cell, z)
			c, e := l.Ground(x+cell, z+cell), l.Ground(x, z+cell)
			add(item{d: d, at: V3{mx, (a+c)/2 - v.y, mz}, low: true, x: x, z: z, h: [4]float64{a, b, c, e}})
		}
	}
}

// ground draws one square of open ground.
func (v *View) ground(it *item) {
	const cell = game.LandCell
	a, b, c, e := it.h[0], it.h[1], it.h[2], it.h[3]
	p := func(dx, h, dz float64) V3 { return v.cam(V3{it.x + dx - v.x, h - v.y, it.z + dz - v.z}) }
	q := [4]V3{p(0, a, 0), p(cell, b, 0), p(cell, c, cell), p(0, e, cell)}
	var room [8]Pt
	P := room[:0]
	for i, m := range q {
		n := q[(i+1)%4]
		if m[2] >= near {
			P = append(P, v.project(m))
		}
		if (m[2] >= near) != (n[2] >= near) {
			P = append(P, v.project(lerp3(m, n)))
		}
	}
	shade := uint8(0)
	if (b-a)*.6+(e-a)*.4 < -.3 { // slopes that face the moon
		shade = 1
	}
	if len(P) > 2 {
		v.f.fill(P, shade)
	}
	// All four sides: each also belongs to a neighbour, whose fill may have
	// covered half of it.
	k := math.Max(.2, .55-it.d/190)
	for i := range q {
		v.seg(q[i], q[(i+1)%4], Green, k)
	}
}

// turn is how many of what is built, in painting order, come before a thing.
func (v *View) turn(all []built, it item) int {
	n, _ := v.turns(all, it)
	return n
}

// arc is the part of the horizon that a thing or a piece of ground covers.
func (it item) arc() arc {
	r := 4.0
	if it.low {
		r = game.LandCell * .8
	}
	a := arc{math.Atan2(it.at[0], it.at[2]), math.Pi}
	if d := math.Hypot(it.at[0], it.at[2]); d > r {
		a.half = math.Asin(r / d)
	}
	return a
}

// turns is turn, and the latest turn that would do: before the first of what is
// built that may hide the thing.
func (v *View) turns(all []built, it item) (turn, latest int) {
	a := it.arc()
	latest = len(all)
	for i := len(all); i > 0; i-- {
		b := all[i-1]
		if !a.meets(b.arc) {
			continue // neither can hide the other
		}
		if it.low && math.Abs(it.at[0]-game.Wrap(b.x-v.x)) < b.reach(0)+9 && math.Abs(it.at[2]-game.Wrap(b.z-v.z)) < b.reach(2)+9 {
			continue // the level ground it stands on
		}
		if b.behind(v, 3, it.at) {
			return i, latest
		}
		latest = i - 1
	}
	return 0, latest
}

// paint draws everything, what is behind first.
func (v *View) paint(l *game.Land, items []item) {
	all := v.farFirst(builtIn(l))
	turns := make([][]item, len(all)+1) // turns[i] comes before all[i]
	// Farther things first, also among those with different turns: each waits for
	// whatever lies behind it, or the ground there would be painted over it.
	// after holds the highest turn so far in every direction.
	sortFar(items)
	const ways = 256
	var after [ways]int
	for _, it := range items {
		n, latest := v.turns(all, it)
		a := it.arc()
		from := int(math.Floor((a.mid - a.half) / (2 * math.Pi) * ways))
		to := min(from+ways-1, int(math.Floor((a.mid+a.half)/(2*math.Pi)*ways)))
		for i := from; i <= to; i++ {
			n = max(n, min(after[(i+2*ways)%ways], latest))
		}
		for i := from; i <= to; i++ {
			after[(i+2*ways)%ways] = max(after[(i+2*ways)%ways], n)
		}
		turns[n] = append(turns[n], it)
	}
	for i, t := range turns {
		for j := range t {
			v.drawItem(&t[j])
		}
		if i < len(all) {
			v.big = true
			v.DrawAt([]Solid{all[i].part}, all[i].x, 0, all[i].z, 0)
			v.big = false
		}
	}
}

func (b built) reach(axis int) (r float64) {
	for _, p := range b.part.V {
		r = math.Max(r, math.Abs(p[axis]))
	}
	return r
}
