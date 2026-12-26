package game

import (
	"math"
	"sync"
)

// Level is a raised box that tanks can stand on. One whose Low is above the
// ground is a bridge: there is room to drive beneath it.
type Level struct {
	X, Z, W, D float64 // centre, and half its size
	Low, Top   float64
}

// Ramp leads down from a level. X, Z is the middle of its high edge and DX, DZ
// the way down, along one axis.
type Ramp struct {
	X, Z, DX, DZ, Top float64
}

const (
	RampLength = 14.0
	RampWidth  = 4.0 // half

	step      = 1.0 // how high a tank can climb at once
	clearance = 3.6 // how much room it needs above it
	side      = 1.8 // how close its middle gets to a wall
	gravity   = 22.0

	landCells = 40
	LandCell  = arena / landCells // the ground is a grid of squares this size
)

// Land is the shape of an arena. It never changes, so all may share it. A nil
// Land is flat and empty.
type Land struct {
	Levels []Level
	Ramps  []Ramp
	nodes  [landCells][landCells]float64
	peak   float64 // the highest open ground

	obstacles []Obstacle
	once      sync.Once
	ways      *ways
}

func newLand(a Arena) *Land {
	l := &Land{Levels: a.Levels, Ramps: a.Ramps}
	rolling := func(x, z float64) float64 {
		const k = 2 * math.Pi / arena
		h := 1.7*math.Sin(x*k*4+1)*math.Cos(z*k*3-.6) + 1.3*math.Sin(z*k*5+x*k*2) + .8*math.Cos(x*k*7-z*k*4)
		// It is level at height 0 around the bases, the hill and whatever is built.
		near := math.Inf(1)
		flat := func(x0, z0, w, d float64) {
			near = math.Min(near, math.Hypot(math.Max(0, math.Abs(Wrap(x-x0))-w), math.Max(0, math.Abs(Wrap(z-z0))-d)))
		}
		flat(0, 0, 6, 6)
		for team := 1; team <= 2; team++ {
			bx, bz := Base(team)
			flat(bx, bz, 3, 3)
		}
		for _, v := range l.Levels {
			flat(v.X, v.Z, v.W, v.D)
		}
		for _, r := range l.Ramps {
			flat(r.X+r.DX*RampLength/2, r.Z+r.DZ*RampLength/2, RampLength/2, RampLength/2)
		}
		return h * a.Rough * math.Max(0, math.Min(1, (near-9)/18))
	}
	for i := range l.nodes {
		for j := range l.nodes[i] {
			x, z := float64(i)*LandCell, float64(j)*LandCell
			l.nodes[i][j] = rolling(x, z)
			for _, o := range a.Obstacles { // which stand on level ground
				if Dist(o.X, o.Z, x, z) < LandCell*1.1 {
					l.nodes[i][j] = rolling(o.X, o.Z)
				}
			}
		}
	}
	for i := range l.nodes {
		for _, h := range l.nodes[i] {
			l.peak = math.Max(l.peak, h)
		}
	}
	for _, o := range a.Obstacles {
		o.Y = l.Ground(o.X, o.Z)
		for _, v := range l.Levels {
			if v.holds(o.X, o.Z, 0) {
				o.Y = math.Max(o.Y, v.Top)
			}
		}
		l.obstacles = append(l.obstacles, o)
	}
	return l
}

// Ground is the height of the open ground, whatever stands on it.
func (l *Land) Ground(x, z float64) float64 {
	if l == nil {
		return 0
	}
	x, z = x/LandCell, z/LandCell
	fx, fz := math.Floor(x), math.Floor(z)
	u, v := x-fx, z-fz
	i, j := ((int(fx)%landCells)+landCells)%landCells, ((int(fz)%landCells)+landCells)%landCells
	i1, j1 := (i+1)%landCells, (j+1)%landCells
	return (l.nodes[i][j]*(1-u)+l.nodes[i1][j]*u)*(1-v) + (l.nodes[i][j1]*(1-u)+l.nodes[i1][j1]*u)*v
}

func (v Level) holds(x, z, more float64) bool {
	return math.Abs(Wrap(x-v.X)) <= v.W+more && math.Abs(Wrap(z-v.Z)) <= v.D+more
}

// at gives the distance down the ramp and to its middle line, and the height.
func (r Ramp) at(x, z float64) (along, aside, h float64) {
	dx, dz := Wrap(x-r.X), Wrap(z-r.Z)
	along, aside = dx*r.DX+dz*r.DZ, math.Abs(dx*r.DZ-dz*r.DX)
	return along, aside, r.Top * (1 - math.Max(0, math.Min(1, along/RampLength)))
}

// Floor is the height a tank at height y would stand at.
func (l *Land) Floor(x, z, y float64) float64 {
	if l == nil {
		return 0
	}
	h := l.Ground(x, z)
	for _, v := range l.Levels {
		if v.Top > h && v.Top <= y+step && v.holds(x, z, 0) {
			h = v.Top
		}
	}
	for _, r := range l.Ramps {
		if along, aside, t := r.at(x, z); t > h && t <= y+step && along >= 0 && along <= RampLength && aside <= RampWidth {
			h = t
		}
	}
	return h
}

// roof is the highest surface there, but for bridges that start above limit.
func (l *Land) roof(x, z, limit float64) float64 {
	if l == nil {
		return 0
	}
	h := l.Ground(x, z)
	for _, v := range l.Levels {
		if v.Low <= limit && v.holds(x, z, 0) {
			h = math.Max(h, v.Top)
		}
	}
	for _, r := range l.Ramps {
		if along, aside, t := r.at(x, z); along >= 0 && along <= RampLength && aside <= RampWidth {
			h = math.Max(h, t)
		}
	}
	return h
}

// solid reports whether a point is inside the ground or something built.
func (l *Land) solid(x, y, z float64) bool {
	if l == nil {
		return false
	}
	if y > 12 {
		return false // above everything
	}
	if l.buried(x, y, z) {
		return true
	}
	for i := range l.Levels {
		if l.Levels[i].solid(x, y, z) {
			return true
		}
	}
	for i := range l.Ramps {
		if l.Ramps[i].solid(x, y, z) {
			return true
		}
	}
	return false
}

func (l *Land) buried(x, y, z float64) bool { return y < l.Ground(x, z)-.05 }

func (v *Level) solid(x, y, z float64) bool { return y > v.Low && y < v.Top && v.holds(x, z, 0) }

func (r *Ramp) solid(x, y, z float64) bool {
	along, aside, h := r.at(x, z)
	return y < h && along >= 0 && along <= RampLength && aside <= RampWidth
}

// wall is how deep a tank at height y is in a wall there, or 0.
func (l *Land) wall(x, z, y float64) (deep float64) {
	if l == nil {
		return 0
	}
	for _, v := range l.Levels {
		if v.Top > y+step && v.Low < y+clearance && v.holds(x, z, side) {
			deep = math.Max(deep, math.Min(v.W+side-math.Abs(Wrap(x-v.X)), v.D+side-math.Abs(Wrap(z-v.Z))))
		}
	}
	for _, r := range l.Ramps {
		if along, aside, h := r.at(x, z); h > y+step && along > 0 && along < RampLength && aside < RampWidth+side {
			deep = math.Max(deep, RampWidth+side-aside)
		}
	}
	return deep
}

// built reports whether anything raised is within a distance.
func (l *Land) built(x, z, within float64) bool {
	if l == nil {
		return false
	}
	for _, v := range l.Levels {
		if v.holds(x, z, within) {
			return true
		}
	}
	for _, r := range l.Ramps {
		if along, aside, _ := r.at(x, z); along > -within && along < RampLength+within && aside < RampWidth+within {
			return true
		}
	}
	return false
}

// Slope is how steeply a tank stands, along its heading and to its right.
func (l *Land) Slope(x, z, y, a float64) (ahead, right float64) {
	if l == nil {
		return 0, 0
	}
	s, c := math.Sincos(a)
	const d = 2.0
	at := func(dx, dz float64) float64 {
		// Where the floor ends the tank juts out; it does not lean over.
		if h := l.Floor(x+dx, z+dz, y); math.Abs(h-y) < 1.3 {
			return h
		}
		return y
	}
	return (at(s*d, c*d) - at(-s*d, -c*d)) / (2 * d), (at(c*d, -s*d) - at(-c*d, s*d)) / (2 * d)
}

// Shut reports whether there is no room for a tank at a place.
func (l *Land) Shut(x, y, z float64) bool {
	return l.wall(x, z, y) > 0 || l.solid(x, y+.2, z) || l.solid(x, y+clearance-.2, z)
}
