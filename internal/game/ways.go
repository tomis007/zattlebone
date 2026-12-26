package game

import (
	"math"
	"sync"
)

// ways is a map of where tanks can drive, for the computer's. Each square of the
// arena has a node for the ground and one for whatever is above it.
type ways struct {
	y    [wayNodes]float64
	ok   [wayNodes]bool
	next [wayNodes][]way
}

type way struct {
	to   int
	cost float64
}

const (
	waySide  = 60
	wayCell  = arena / waySide
	wayNodes = waySide * waySide * 2
	fallCost = 20.0
)

func wayPlace(n int) (x, z float64) {
	n %= waySide * waySide
	return Wrap((float64(n/waySide) + .5) * wayCell), Wrap((float64(n%waySide) + .5) * wayCell)
}

func waySquare(i, j int) int { return (i+waySide)%waySide*waySide + (j+waySide)%waySide }

// find builds the map the first time.
func (l *Land) find() *ways {
	l.once.Do(func() {
		m := &ways{}
		for n := range waySide * waySide {
			x, z := wayPlace(n)
			low, high := l.Floor(x, z, 0), l.Floor(x, z, 99)
			for layer, y := range []float64{low, high} {
				i := n + layer*waySide*waySide
				m.y[i] = y
				m.ok[i] = (layer == 0 || high > low+step) && !l.solid(x, y+step, z) && l.wall(x, z, y) == 0 && l.beside(x, z, y, .4) == nil
			}
		}
		for i := range m.next {
			if !m.ok[i] {
				continue
			}
			n := i % (waySide * waySide)
			x, z := wayPlace(n)
			for dx := -1; dx <= 1; dx++ {
				for dz := -1; dz <= 1; dz++ {
					if dx == 0 && dz == 0 {
						continue
					}
					to := waySquare(n/waySide+dx, n%waySide+dz)
					tx, tz := wayPlace(to)
					y, fell, ok := l.drive(x, z, m.y[i], tx, tz)
					if !ok {
						continue
					}
					if hi := to + waySide*waySide; m.ok[hi] && math.Abs(m.y[hi]-y) < step {
						to = hi
					} else if !m.ok[to] || math.Abs(m.y[to]-y) >= step {
						continue
					}
					cost := math.Hypot(float64(dx), float64(dz)) * wayCell
					if fell {
						cost += fallCost
					}
					m.next[i] = append(m.next[i], way{to, cost})
				}
			}
		}
		l.ways = m
	})
	return l.ways
}

// beside is an obstacle that a tank there would touch, or come within more of.
func (l *Land) beside(x, z, y, more float64) *Obstacle {
	for i := range l.obstacles {
		if o := &l.obstacles[i]; o.level(y) && Dist(o.X, o.Z, x, z) < o.Shape.size().block+more {
			return o
		}
	}
	return nil
}

// drive goes straight from one place to another, and reports the height it ends
// at, whether it fell off something, and whether nothing was in the way.
func (l *Land) drive(x, z, y, tx, tz float64) (end float64, fell, ok bool) {
	dx, dz := Wrap(tx-x), Wrap(tz-z)
	d := math.Hypot(dx, dz)
	n := math.Ceil(d)
	was := l.wall(x, z, y)
	for i := 1.0; i <= n; i++ {
		px, pz := x+dx*i/n, z+dz*i/n
		if deep := l.wall(px, pz, y); deep > was {
			return y, fell, false
		} else {
			was = deep
		}
		if o := l.beside(px, pz, y, .4); o != nil && Dist(o.X, o.Z, px, pz) < Dist(o.X, o.Z, x, z) {
			return y, fell, false
		}
		h := l.Floor(px, pz, y)
		fell = fell || h < y-step*1.2
		y = h
	}
	return y, fell, true
}

// nearest is a node from which a tank at this place could set out.
func (m *ways) nearest(x, z, y float64) int {
	best, found := math.Inf(1), -1
	i, j := int(math.Floor(x/wayCell)), int(math.Floor(z/wayCell))
	for di := -3; di <= 3; di++ {
		for dj := -3; dj <= 3; dj++ {
			n := waySquare(i+di+waySide, j+dj+waySide)
			px, pz := wayPlace(n)
			for _, k := range [2]int{n, n + waySide*waySide} {
				if !m.ok[k] {
					continue
				}
				if d := Dist(px, pz, x, z) + 5*math.Max(0, math.Abs(m.y[k]-y)-.5); d < best {
					best, found = d, k
				}
			}
		}
	}
	return found
}

type visit struct {
	node int
	rank float64
}

// queue is a heap: the first has the lowest rank.
type queue []visit

func (q *queue) push(v visit) {
	*q = append(*q, v)
	h := *q
	for i := len(h) - 1; i > 0; {
		up := (i - 1) / 2
		if h[up].rank <= h[i].rank {
			break
		}
		h[up], h[i] = h[i], h[up]
		i = up
	}
}

func (q *queue) pop() visit {
	h := *q
	first, last := h[0], len(h)-1
	h[0] = h[last]
	h = h[:last]
	for i := 0; ; {
		least := i
		for down := 2*i + 1; down <= 2*i+2 && down < last; down++ {
			if h[down].rank < h[least].rank {
				least = down
			}
		}
		if least == i {
			break
		}
		h[i], h[least] = h[least], h[i]
		i = least
	}
	*q = h
	return first
}

// search is the notes of one search, kept for the next. Those of a node only
// count if seen says they are from this turn.
type search struct {
	turn uint32
	seen [wayNodes]uint32
	cost [wayNodes]float64
	came [wayNodes]int32
	q    queue
}

var searches = sync.Pool{New: func() any { return &search{} }}

// path is the shortest way between two nodes, without the first; nil if none.
func (m *ways) path(from, to int) []int {
	tx, tz := wayPlace(to)
	guess := func(n int) float64 {
		x, z := wayPlace(n)
		return Dist(x, z, tx, tz)
	}
	s := searches.Get().(*search)
	defer searches.Put(s)
	if s.turn++; s.turn == 0 { // went all the way round
		clear(s.seen[:])
		s.turn = 1
	}
	s.seen[from], s.cost[from] = s.turn, 0
	s.q = append(s.q[:0], visit{from, guess(from)})
	for len(s.q) > 0 {
		v := s.q.pop()
		if v.node == to {
			n := 0
			for i := to; i != from; i = int(s.came[i]) {
				n++
			}
			out := make([]int, n)
			for i := to; i != from; i = int(s.came[i]) {
				n--
				out[n] = i
			}
			return out
		}
		if v.rank > s.cost[v.node]+guess(v.node)+1e-9 {
			continue // a better way was found since
		}
		for _, e := range m.next[v.node] {
			if c := s.cost[v.node] + e.cost; s.seen[e.to] != s.turn || c < s.cost[e.to] {
				s.seen[e.to], s.cost[e.to], s.came[e.to] = s.turn, c, int32(v.node)
				s.q.push(visit{e.to, c + guess(e.to)})
			}
		}
	}
	return nil
}

// route is the bearing in which to set out for a place.
func (w *World) route(t *Tank, x, z, y, dt float64) float64 {
	b := &t.brain
	b.plan -= dt
	if b.plan <= 0 || Dist(t.X, t.Z, b.wayX, b.wayZ) < 3 {
		b.plan = .5
		b.wayX, b.wayZ = w.waypoint(t, x, z, y)
	}
	return math.Atan2(Wrap(b.wayX-t.X), Wrap(b.wayZ-t.Z))
}

func (w *World) waypoint(t *Tank, x, z, y float64) (wx, wz float64) {
	l := w.Land
	if l == nil {
		l = &Land{obstacles: w.Obstacles}
	}
	reach := func(x, z, y float64) bool {
		end, fell, ok := l.drive(t.X, t.Z, t.Y, x, z)
		return ok && !fell && math.Abs(end-y) < 1.5
	}
	if Dist(t.X, t.Z, x, z) < 70 && reach(x, z, y) || w.Land == nil {
		return x, z
	}
	m := l.find()
	from, to := m.nearest(t.X, t.Z, t.Y), m.nearest(x, z, y)
	if from < 0 || to < 0 {
		return x, z
	}
	p := m.path(from, to)
	if len(p) == 0 {
		return x, z
	}
	for i := min(len(p), 12) - 1; i > 0; i-- { // cut corners
		if px, pz := wayPlace(p[i]); reach(px, pz, m.y[p[i]]) {
			return px, pz
		}
	}
	return wayPlace(p[0])
}
