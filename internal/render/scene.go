package render

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"
)

type V3 [3]float64 // x right, y up, z forward

// Solid is a convex part; a two-point face is just a line.
type Solid struct {
	V []V3
	F [][]int
	L map[int][]edge3 // detail on faces
}

func ring(w0, w1, y, z0, z1 float64) []V3 {
	return []V3{{-w0, y, z0}, {w0, y, z0}, {w1, y, z1}, {-w1, y, z1}}
}

func stack(rings ...[]V3) Solid {
	s := Solid{F: [][]int{{0, 1, 2, 3}}}
	for k, r := range rings {
		s.V = append(s.V, r...)
		if k == len(rings)-1 {
			break
		}
		for i := 0; i < 4; i++ {
			a, b := k*4+i, k*4+(i+1)%4
			s.F = append(s.F, []int{a, b, b + 4, a + 4})
		}
	}
	n := len(s.V) - 4
	s.F = append(s.F, []int{n, n + 1, n + 2, n + 3})
	return s
}

// prism is an n-sided drum with radius r0 at height y0 and r1 at y1.
func prism(n int, r0, r1, y0, y1 float64) Solid {
	var s Solid
	var bottom, top []int
	for i := range n {
		sin, cos := math.Sincos(float64(i) / float64(n) * 2 * math.Pi)
		s.V = append(s.V, V3{sin * r0, y0, cos * r0}, V3{sin * r1, y1, cos * r1})
		j := (i + 1) % n
		s.F = append(s.F, []int{2 * i, 2 * j, 2*j + 1, 2*i + 1})
		bottom, top = append(bottom, 2*i), append(top, 2*i+1)
	}
	s.F = append(s.F, bottom, top)
	return s
}

func box(w, h, d float64) []Solid {
	return []Solid{stack(ring(w, w, 0, -d, d), ring(w, w, h, -d, d))}
}

var (
	shell = []Solid{{V: append(ring(.15, .15, 1.6, -.4, -.4), V3{-.15, 1.9, -.4}, V3{.15, 1.9, -.4}, V3{0, 1.75, .6}), F: [][]int{{0, 1, 6}, {4, 5, 6}, {0, 4, 6}, {1, 5, 6}, {0, 1, 5, 4}}}}

	disc   = []Solid{prism(8, 1.2, 3.2, .7, 1.6), prism(8, 1.7, .7, 1.6, 2.7)}
	rocket = []Solid{
		{V: []V3{{-.6, .4, -1.8}, {.6, .4, -1.8}, {.6, 1.6, -1.8}, {-.6, 1.6, -1.8}, {0, 1, 2.2}}, F: [][]int{{0, 1, 2, 3}, {0, 1, 4}, {1, 2, 4}, {2, 3, 4}, {3, 0, 4}}},
		{V: []V3{{0, 1.6, -1.8}, {0, 2.5, -2.2}}, F: [][]int{{0, 1}}},
		{V: []V3{{-.6, 1, -1.8}, {-1.6, 1, -2.2}}, F: [][]int{{0, 1}}},
		{V: []V3{{.6, 1, -1.8}, {1.6, 1, -2.2}}, F: [][]int{{0, 1}}},
	}
	flag = []Solid{line(0, 0, 0, 5), line(0, 5, 1.8, 4.3), line(1.8, 4.3, 0, 3.6)}
	// The pickups can be told apart from afar.
	gems = [...][]Solid{
		game.Armour: {prism(6, 1.1, 1.1, .6, 2.4)},                               // a block of plate
		game.Rapid:  {prism(4, 1.1, .05, .4, 1.4), prism(4, 1.1, .05, 1.6, 2.6)}, // two arrows, up
		game.Radar:  {line(0, .4, 0, 1.4), prism(8, .15, 1.5, 1.4, 2.4)},         // a dish on a mast
	}
)

func line(x0, y0, x1, y1 float64) Solid {
	return Solid{V: []V3{{x0, y0, 0}, {x1, y1, 0}}, F: [][]int{{0, 1}}}
}

var mountains = []float64{3, 9, 5, 13, 7, 4, 10, 17, 8, 5, 12, 6, 3, 8, 15, 9, 4, 7, 11, 5, 14, 8, 4, 10, 6, 16, 9, 5, 8, 12, 6, 4}

const eye, near = 2.0, 0.5

type View struct {
	f           *Frame
	x, z        float64
	sin, cos    float64
	focal       float64
	cx, horizon float64
	hue         int        // of models
	y           float64    // height of the eye
	lean        [2]float64 // how what is drawn slopes, along its heading and to its right
	rise        float64    // of a tank's gun, against its hull
	big         bool       // draw it although its middle is behind
	zoomed      bool
}

// zoom is how much larger things look through a Lancer's sight.
const zoom = 2.5

func NewView(f *Frame, x, y, z, a float64) *View {
	s, c := math.Sincos(a)
	w, h := float64(f.W), float64(f.H)
	return &View{f: f, x: x, y: y + eye, z: z, sin: s, cos: c, focal: math.Min(w*0.8, h*1.45), cx: w / 2, horizon: h * 0.53, hue: Green}
}

func (v *View) cam(p V3) V3 { return V3{p[0]*v.cos - p[2]*v.sin, p[1], p[0]*v.sin + p[2]*v.cos} }

func lerp3(p, q V3) V3 { // point where p-q crosses the near plane
	t := (near - p[2]) / (q[2] - p[2])
	return V3{p[0] + (q[0]-p[0])*t, p[1] + (q[1]-p[1])*t, near}
}

func (v *View) project(p V3) Pt {
	return Pt{v.cx + p[0]*v.focal/p[2], v.horizon - p[1]*v.focal/p[2]}
}

func (v *View) seg(p, q V3, hue int, k float64) {
	if p[2] < near && q[2] < near {
		return
	}
	if p[2] < near {
		p = lerp3(p, q)
	} else if q[2] < near {
		q = lerp3(p, q)
	}
	a, b := v.project(p), v.project(q)
	v.f.Line(a.X, a.Y, b.X, b.Y, hue, k)
}

func fade(z float64) float64 { return math.Max(.35, math.Min(1, 1.1-z/140)) }

func (v *View) Sky(now float64) {
	far := func(az, h float64) V3 {
		s, c := math.Sincos(az)
		return v.cam(V3{s * 100, h, c * 100})
	}
	if v.f.W >= 240 {
		for i := range 260 { // stars
			r := func(k float64) float64 { return math.Mod(float64(i+1)*k, 1) }
			p := far(r(.618034)*2*math.Pi, 6+70*r(.754878)*r(.754878))
			if p[2] < near {
				continue
			}
			at := v.project(p)
			v.f.plot(int(at.X), int(at.Y), White, .5+.4*r(.41421))
		}
	}
	disc := func(az, h, r float64, shade uint8, edge float64) {
		P := make([]Pt, 0, 28)
		for i := range 28 {
			s, c := math.Sincos(float64(i) / 28 * 2 * math.Pi)
			p := far(az+c*r/100, h+s*r)
			if p[2] < near {
				return
			}
			P = append(P, v.project(p))
		}
		v.f.fill(P, shade)
		for i, p := range P {
			q := P[(i+1)%len(P)]
			if edge > 0 {
				v.f.Line(p.X, p.Y, q.X, q.Y, White, edge)
			}
		}
	}
	// The moon has a face where there is room for it.
	small := v.f.W < 220
	if small {
		disc(.42, 25, 5, 0, .75)
	} else {
		disc(.42, 25, 5, White*Levels+2, .75)
	}
	for _, c := range [][3]float64{{-1.6, 1.2, 1.1}, {1.4, -.6, 1.5}, {-1, -2.3, .7}, {1.5, 2.6, .6}} {
		if !small {
			disc(.42+c[0]/100, 25+c[1], c[2], White*Levels+1, 0)
		}
	}
	v.mountains()
	// The volcano: rocks thrown from the tallest peak.
	const peak = 7
	step := 2 * math.Pi / float64(len(mountains))
	for i := range 9 {
		t := math.Mod(now*.45+float64(i)*.37, 1) * 2
		side := (math.Mod(float64(i)*.618, 1) - .5) * .1
		at := func(t float64) V3 { return far(peak*step+side*t, mountains[peak]+7*t-5*t*t) }
		if t > .1 {
			v.seg(at(t-.1), at(t), Green, 1-t*.3)
		}
	}
}

// Draw paints a model: faces first to hide what is behind, then edges.
func (v *View) Draw(parts []Solid, x, z, heading float64) { v.DrawAt(parts, x, 0, z, heading) }

func (v *View) DrawAt(parts []Solid, x, y, z, heading float64) {
	dx, dz := game.Wrap(x-v.x), game.Wrap(z-v.z)
	o := v.cam(V3{dx, 0, dz})
	if o[2] < -8 && !v.big {
		return
	}
	s, c := math.Sincos(heading)
	place := func(p V3) V3 {
		return v.cam(V3{dx + p[0]*c + p[2]*s, p[1] + y - v.y + p[2]*v.lean[0] + p[0]*v.lean[1], dz - p[0]*s + p[2]*c})
	}
	d := math.Hypot(dx, dz)
	if v.big { // to the nearest side, not the middle
		w := V3{}
		for _, p := range parts[0].V {
			w[0], w[2] = math.Max(w[0], math.Abs(p[0])), math.Max(w[2], math.Abs(p[2]))
		}
		d = math.Hypot(math.Max(0, math.Abs(dx)-w[0]), math.Max(0, math.Abs(dz)-w[2]))
	}
	k := fade(d)
	detail := v.focal/math.Max(d, 1) > 14 // only where there is room for it
	var roomV [32]V3                      // enough for every part, so that nothing is allocated
	var roomF [24]int
	var roomP [16]Pt
	for _, part := range parts {
		V := append(roomV[:0], part.V...)
		var mid V3
		hidden := true
		for i, p := range part.V {
			V[i] = place(p)
			hidden = hidden && V[i][2] < near
			for j := range mid {
				mid[j] += V[i][j] / float64(len(V))
			}
		}
		if hidden {
			continue
		}
		if len(part.F[0]) == 2 {
			v.seg(V[0], V[1], v.hue, k)
			continue
		}
		front := roomF[:0]
		for id, face := range part.F {
			a, b, d := V[face[0]], V[face[1]], V[face[2]]
			var u, w, m V3
			for j := range u {
				u[j], w[j], m[j] = b[j]-a[j], d[j]-a[j], a[j]-mid[j]
			}
			n := V3{u[1]*w[2] - u[2]*w[1], u[2]*w[0] - u[0]*w[2], u[0]*w[1] - u[1]*w[0]}
			dot := func(q V3) float64 { return n[0]*q[0] + n[1]*q[1] + n[2]*q[2] }
			if dot(a)*dot(m) >= 0 {
				continue
			}
			front = append(front, id)
			if dot(m) < 0 {
				n = V3{-n[0], -n[1], -n[2]}
			}
			P := roomP[:0]
			for i := range face {
				p, q := V[face[i]], V[face[(i+1)%len(face)]]
				if p[2] >= near {
					P = append(P, v.project(p))
				}
				if (p[2] >= near) != (q[2] >= near) {
					P = append(P, v.project(lerp3(p, q)))
				}
			}
			if len(P) > 2 {
				v.f.fill(P, v.facing(n, k))
			}
		}
		for _, id := range front {
			face := part.F[id]
			for i := range face {
				v.seg(V[face[i]], V[face[(i+1)%len(face)]], v.hue, k)
			}
			if detail {
				k := k * .7
				if v.big { // these faces are lighter
					k = 1
				}
				for _, l := range part.L[id] {
					v.seg(place(l.a), place(l.b), v.hue, k)
				}
			}
		}
	}
}

// The light above which a face is bright, or not dark. No face that stands still
// may have just this much: rounding would switch its shade as the player turns.
const bright, dim = .4, .12

// light is how much of the moon's light falls on a face with this normal.
func (v *View) light(n V3) float64 {
	size := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
	return ((n[0]*v.cos+n[2]*v.sin)*.55 + n[1]*.7 + (n[2]*v.cos-n[0]*v.sin)*.45) / size
}

// facing is the shade of a face with this normal: the moon is up on the right.
func (v *View) facing(n V3, k float64) uint8 {
	light := v.light(n)
	dark := uint8(v.hue * Levels)
	switch {
	case light > bright && k >= .5:
		return dark + 2
	case light > dim || k >= .5:
		return dark + 1
	}
	return 0
}

// mountains are two rows: the nearer hills hide the feet of the far ones.
func (v *View) mountains() {
	n := len(mountains)
	step := 2 * math.Pi / float64(n)
	at := func(i, h float64) V3 {
		s, c := math.Sincos(i * step)
		return v.cam(V3{s * 100, h, c * 100})
	}
	fill := func(shade uint8, p ...V3) {
		var room [8]Pt
		P := room[:0]
		for _, q := range p {
			if q[2] < near {
				return
			}
			P = append(P, v.project(q))
		}
		v.f.fill(P, shade)
	}
	for i, h := range mountains {
		x, next := float64(i), mountains[(i+1)%n]
		top, foot, end := at(x, h), at(x+.4, h*.35), at(x+1, next)
		fill(1, top, foot, at(x, 0))
		fill(1, top, end, foot)
		v.seg(top, end, Green, .5)
		v.seg(top, foot, Green, .4)
		v.seg(foot, end, Green, .4)
	}
	for i := range n * 2 {
		x := float64(i) / 2
		h, next := mountains[(i*7+3)%n]*.3, mountains[(i*7+10)%n]*.3
		fill(0, at(x, 0), at(x, h), at(x+.5, next), at(x+.5, 0))
		v.seg(at(x, h), at(x+.5, next), Green, .6)
		v.seg(at(x, h), at(x+.22, 0), Green, .4)
	}
	v.f.Line(0, v.horizon, float64(v.f.W), v.horizon, Green, .5)
}

func (v *View) Tank(class game.Class, x, y, z, heading float64) {
	v.tank(class, x, y, z, heading, v.focal*4/math.Hypot(game.Wrap(x-v.x), game.Wrap(z-v.z)) < 46)
}

func (v *View) tank(class game.Class, x, y, z, heading float64, small bool) {
	dx, dz := game.Wrap(x-v.x), game.Wrap(z-v.z)
	v.DrawAt(tanks[class].raised(v.rise).parts(math.Sin(heading)*dx+math.Cos(heading)*dz, v.y-y, small), x, y, z, heading)
}

// inFront reports whether a label at x, z could appear on screen.
func (v *View) inFront(x, z, limit float64) bool {
	o := v.cam(V3{game.Wrap(x - v.x), 0, game.Wrap(z - v.z)})
	return o[2] > 2 && o[2] < limit && math.Abs(o[0])*v.focal <= o[2]*(v.cx+v.f.adv*8)
}

func (v *View) Name(x, y, z float64, s string, hue int) {
	o := v.cam(V3{game.Wrap(x - v.x), 0, game.Wrap(z - v.z)})
	if o[2] > 2 && o[2] < 140 {
		// These move about, so notes do not make way for them.
		defer func(n int) { v.f.said = v.f.said[:n] }(len(v.f.said))
		v.f.Text(v.cx+o[0]*v.focal/o[2], v.horizon-(y+3.5-v.y)*v.focal/o[2]-v.f.lead, s, hue, .5)
	}
}

// UI is what a player's screen shows besides the battlefield.
type UI struct {
	Screen int    // 0 battle, 1 scoreboard, 2 high scores, 3 own record
	Status string // technical details, on the scoreboard
	Note   string // a message for this player only
	Help   bool   // list the keys at the bottom
	Scores []scores.Entry

	Record *scores.Record // nil without a key
	Key    string         // fingerprint of the player's own, or empty
	Keys   bool           // whether records are kept
	Class  game.Class     // chosen on the start screen
}

// tankHue tells friend from foe: white is our side, red the enemy, and green what
// is our own.
func tankHue(me, t *game.Tank) int {
	switch {
	case t == me:
		return Green
	case game.Hostile(me, t):
		return Red
	}
	return White
}

// trail is the streak behind a shell: pieces that fade with their distance, as
// other things may stand among them.
func (v *View) trail(s game.Shot, hue int, add func(x, y, z float64, draw func())) {
	const pieces, long = 4, 3.0
	sin, cos := math.Sincos(s.A)
	at := func(back float64) (x, y, z float64) { return s.X - sin*back, s.Y - s.Rise*back, s.Z - cos*back }
	for i := range pieces {
		from := float64(i) * long
		to := math.Min(from+long, s.Gone-muzzleGap) // not from inside the tank
		if to <= from {
			return
		}
		x0, y0, z0 := at(from)
		x1, y1, z1 := at(to)
		add((x0+x1)/2, (y0+y1)/2-1, (z0+z1)/2, func() {
			p := v.cam(V3{game.Wrap(x0 - v.x), y0 - v.y, game.Wrap(z0 - v.z)})
			q := v.cam(V3{game.Wrap(x1 - v.x), y1 - v.y, game.Wrap(z1 - v.z)})
			v.seg(p, q, hue, 1-.2*float64(i))
		})
	}
}

const muzzleGap = 6.5 // from a tank's middle to clear of the longest gun

// sideHue is white for our own side's things and red for the enemy's.
func sideHue(team int, me *game.Tank) int {
	if team == me.Team {
		return White
	}
	return Red
}

func holderHue(w *game.World, me *game.Tank) int {
	if w.Holder == 0 || w.Holder == game.Contested {
		return Green
	}
	return sideHue(w.Holder, me)
}

// marks are the rings around the hill or the bases.
func (v *View) marks(w *game.World, me *game.Tank) (out []item) {
	ring := func(x, z, r float64, hue int) {
		dx, dz := game.Wrap(x-v.x), game.Wrap(z-v.z)
		k, y := fade(math.Hypot(dx, dz)), w.Land.Floor(x, z, 99)
		const n = 24
		at := func(i int) V3 {
			s, c := math.Sincos(float64(i) / n * 2 * math.Pi)
			return V3{dx + s*r, y - v.y, dz + c*r}
		}
		for i := range n { // in pieces, as other things stand among them
			a := at(i)
			out = append(out, item{d: math.Hypot(a[0], a[2]) - 7, at: V3{a[0], a[1] + 1, a[2]}, draw: func() {
				p := v.cam(a)
				v.seg(p, v.cam(at(i+1)), hue, k)
				if i%6 == 0 { // corner posts can be seen from far off
					v.seg(p, V3{p[0], p[1] + 3, p[2]}, hue, k)
				}
			}})
		}
	}
	switch w.Rules.Mode {
	case "hill":
		ring(0, 0, game.HillRadius, holderHue(w, me))
	case "ctf":
		for team := 1; team <= 2; team++ {
			x, z := game.Base(team)
			ring(x, z, game.BaseRadius, sideHue(team, me))
		}
	}
	return out
}

// battlefield draws what can be seen from a tank.
func battlefield(f *Frame, w *game.World, me *game.Tank) *View {
	f.Clear()
	v := NewView(f, me.X, me.Y, me.Z, me.A)
	if me.Using(game.Zoomed) {
		// Look up or down with the gun, so that the sights stay where they would
		// be without the zoom.
		H := float64(f.H)
		aim := math.Max(H*.33, math.Min(H*.75, v.horizon-me.Rise*v.focal))
		v.focal *= zoom
		v.zoomed = true
		v.horizon = aim + me.Rise*v.focal
	}
	v.Sky(w.Time)

	items := make([]item, 0, 640)
	if w.Land != nil {
		v.cells(w.Land, func(it item) { items = append(items, it) })
	}
	// Things are painted after the ground they stand on.
	add := func(x, y, z float64, draw func()) {
		dx, dz := game.Wrap(x-v.x), game.Wrap(z-v.z)
		items = append(items, item{d: math.Hypot(dx, dz) - 7, at: V3{dx, y + 1 - v.y, dz}, draw: draw})
	}
	items = append(items, v.marks(w, me)...)
	for _, o := range w.Obstacles {
		add(o.X, o.Y, o.Z, func() { v.DrawAt(models[o.Shape], o.X, o.Y, o.Z, o.A) })
	}
	for _, t := range w.Tanks {
		// Tanks that have just come back flicker while nothing can hurt them.
		if t != me && t.Dead <= 0 && math.Mod(t.Shield, .3) < .2 && !w.Hidden(me, t) {
			add(t.X, t.Y, t.Z, func() {
				v.lean[0], v.lean[1] = w.Land.Slope(t.X, t.Z, t.Y, t.A)
				hue := tankHue(me, t)
				v.hue = hue
				away := math.Sin(t.A)*game.Wrap(t.X-v.x)+math.Cos(t.A)*game.Wrap(t.Z-v.z) > 0
				flash := func(ahead bool) {
					if ago, ok := t.Fired(); ok && away == ahead {
						v.hue = White
						v.DrawAt(tanks[t.Class].flash(t.Rise-v.lean[0], ago), t.X, t.Y, t.Z, t.A)
						v.hue = hue
					}
				}
				shield := func(ahead bool) {
					if t.Using(game.Guard) && away == ahead {
						v.hue = White
						v.DrawAt(barrier, t.X, t.Y, t.Z, t.A)
						v.hue = hue
					}
				}
				shield(true) // the tank hides them, seen from the rear
				flash(true)
				v.rise = t.Rise - v.lean[0]
				v.Tank(t.Class, t.X, t.Y, t.Z, t.A)
				v.rise = 0
				flash(false)
				shield(false)
				v.hue = Green
				// One that has taken a hit throws sparks now and then.
				if age := math.Mod(w.Time+float64(t.ID)*.37, 1.1); t.Damage > 0 && age < game.SparkLife {
					side := math.Sin(math.Floor((w.Time+float64(t.ID)*.37)/1.1) * 2.4)
					v.burst(game.Burst{X: t.X + side, Y: t.Y + 2.4, Z: t.Z + side*.5, Age: age, Spark: true})
				}
				v.lean = [2]float64{}
			})
		}
		if s := t.Shot; s.Live {
			hue := tankHue(me, t)
			v.trail(s, hue, add)
			add(s.X, s.Y-1, s.Z, func() {
				v.hue, v.lean[0] = hue, s.Rise
				v.DrawAt(shell, s.X, s.Y-game.ShellHeight, s.Z, s.A)
				v.hue, v.lean[0] = Green, 0
			})
		}
	}
	if s := w.Saucer; s.Live {
		add(s.X, s.Y, s.Z, func() { v.DrawAt(disc, s.X, s.Y+.25*math.Sin(w.Time*3), s.Z, w.Time*2) })
	}
	if m := w.Missile; m.Live {
		add(m.X, m.Floor+m.Y, m.Z, func() { v.DrawAt(rocket, m.X, m.Floor+m.Y, m.Z, m.A) })
	}
	for _, p := range w.Pickups {
		add(p.X, p.Y, p.Z, func() {
			v.hue = White
			v.DrawAt(gems[p.Kind], p.X, p.Y, p.Z, w.Time*2)
			v.hue = Green
		})
	}
	if w.Rules.Mode == "ctf" {
		for i, g := range w.Flags {
			if g.Carrier == me.ID {
				continue // it is on our own roof
			}
			if t := w.Find(g.Carrier); g.Carrier != 0 && t != nil && w.Hidden(me, t) {
				continue // or it would show where the tank is
			}
			y := g.Y
			if g.Carrier != 0 {
				y += 2.2
			}
			add(g.X, y, g.Z, func() {
				v.hue = sideHue(i+1, me)
				v.DrawAt(flag, g.X, y, g.Z, w.Time)
				v.hue = Green
			})
		}
	}
	for _, c := range w.Smoke {
		add(c.X, c.Y, c.Z, func() { v.smoke(c) })
	}
	for _, b := range w.Bursts {
		if game.Dist(b.X, b.Z, me.X, me.Z) > .1 { // not from inside our own wreck
			add(b.X, b.Y, b.Z, func() { v.burst(b) })
		}
	}
	v.paint(w.Land, items)
	if w.InSmoke(me) {
		v.haze(w.Time)
	}
	return v
}

// replay shows the moment from the killer's tank, or reports that it cannot.
func replay(f *Frame, w *game.World, me *game.Tank) bool {
	if me.Dead <= 0 || me.Down < game.ReplayAfter || me.Killer == 0 || w.Past == nil || w.Over > 0 {
		return false
	}
	killer := w.Past.Find(me.Killer)
	if killer == nil || killer.Dead > 0 {
		return false
	}
	v := battlefield(f, w.Past, killer)
	gunsight(f, v, killer, w.Past.Locked(killer))
	if past := w.Past.Find(me.ID); past != nil && past.Dead <= 0 {
		v.Name(past.X, past.Y, past.Z, "You", White)
	}
	W, H := float64(f.W), float64(f.H)
	f.Text(W/2, f.lead, "Replay: seen by "+killer.Name, Red, .5)
	f.Text(W/2, H-f.lead*2, "Back in "+strconv.Itoa(int(math.Ceil(me.Dead)))+"   Space to skip   "+nextTank(me), White, .5)
	return true
}

// Render draws the whole view for one player.
func Render(f *Frame, w *game.World, me *game.Tank, ui UI) {
	defer func() { // on top of everything, the replay too
		if ui.Note != "" {
			x := float64(f.W) / 2
			f.Text(x, f.clearOf(x, float64(f.H)*.76, ui.Note, .5), ui.Note, White, .5)
		}
	}()
	if ui.Screen == 0 && replay(f, w, me) {
		return
	}
	v := battlefield(f, w, me)
	// Our own front shield, blinking when it is about to end.
	if me.Using(game.Guard) && (me.Active > 1 || math.Mod(me.Active, .3) < .2) {
		v.hue = White
		v.DrawAt(visor, me.X, me.Y, me.Z, me.A)
		v.hue = Green
	}
	hud(f, v, w, me, ui.Help)
	switch {
	case w.Over > game.ResultsTime/2 || ui.Screen == 1 && w.Over <= 0:
		scoreboard(f, w, me, ui.Status)
	case w.Over > 0 || ui.Screen == 2:
		highScores(f, w, me, ui)
	case ui.Screen == 3:
		ownRecord(f, ui)
	case ui.Screen == ControlsScreen:
		controls(f, me.Class)
	case me.Dead > 0:
		destroyed(f, me)
	default:
		gunsight(f, v, me, w.Locked(me))
		leadPip(f, v, w, me)
		for _, t := range w.Tanks {
			if t != me && t.Dead <= 0 && v.inFront(t.X, t.Z, 140) && w.SeesTank(me, t) {
				v.Name(t.X, t.Y, t.Z, t.Name, tankHue(me, t))
			}
		}
		for _, p := range w.Pickups {
			if v.inFront(p.X, p.Z, 70) && game.Dist(p.X, p.Z, me.X, me.Z) < 70 && w.Sees(me, p.X, p.Y+1.8, p.Z) {
				v.Name(p.X, p.Y, p.Z, p.Kind.String(), White)
			}
		}
		for _, p := range w.Pings {
			if p.Team == me.Team && p.By != me.ID {
				v.ping(p)
			}
		}
		if me.Mark > 0 {
			hitMarker(f, v, me)
		}
		// Below the radar and the teams' scores, and as far as there is room
		// above the sights.
		y := 2*dialSize(f) + f.lead*1.4
		if me.Team > 0 {
			y += f.lead * 2
		}
		for _, text := range []string{w.Banner.Text, me.Call.Text} {
			if text != "" {
				f.Text(float64(f.W)/2, y, text, White, .5)
				y += f.lead
			}
		}
	}
}

// destroyed cracks the windshield and says who did it.
func destroyed(f *Frame, me *game.Tank) {
	W, H := float64(f.W), float64(f.H)
	r := rand.New(rand.NewPCG(uint64(me.ID), uint64(me.Deaths)))
	for i := range 13 {
		a, x, y := float64(i)/13*2*math.Pi+r.Float64()*.3, W*.53, H*.48
		for j := range 6 {
			l, b := W*(.05+r.Float64()*.08), a+(r.Float64()-.5)*1.1
			nx, ny := x+math.Cos(b)*l, y+math.Sin(b)*l
			f.Line(x, y, nx, ny, White, 1)
			if j == 1 || j == 3 {
				c := b + 1 - 2*float64(r.IntN(2))
				f.Line(nx, ny, nx+math.Cos(c)*l*.8, ny+math.Sin(c)*l*.8, White, 1)
			}
			x, y = nx, ny
		}
	}
	y, half := H*.68, f.adv*17
	f.Box(W/2-half, y-f.lead, half*2, f.lead*7)
	f.Text(W/2, y, "Destroyed by "+me.KilledBy, Red, .5)
	f.Text(W/2, y+f.lead*2, "Back in "+strconv.Itoa(int(math.Ceil(me.Dead))), White, .5)
	f.Text(W/2, y+f.lead*4, nextTank(me), Green, .5)
}

// nextTank says in which tank a player comes back, and how to change it.
func nextTank(me *game.Tank) string {
	class := me.Class
	if me.Changing {
		class = me.Next
	}
	return "C tank: " + class.String()
}

func scoreboard(f *Frame, w *game.World, me *game.Tank, status string) {
	ts := slices.Clone(w.Tanks)
	sort.SliceStable(ts, func(i, j int) bool {
		if ts[i].Team != ts[j].Team {
			return ts[i].Team < ts[j].Team
		}
		return ts[i].Kills > ts[j].Kills || ts[i].Kills == ts[j].Kills && ts[i].Deaths < ts[j].Deaths
	})
	title := w.Rules.Aim()
	if w.Over > 0 {
		title = w.Winner
	}
	// Drop rows from the bottom if the window is too short, but never our own.
	extra := 0
	if w.Over > 0 && len(w.Medals) > 0 {
		extra = len(w.Medals) + 1
	}
	room := max(1, int(float64(f.H)/f.lead)-8-extra)
	if len(ts) > room {
		mine := slices.Index(ts, me)
		if mine >= room {
			ts[room-1] = me
		}
		ts = ts[:room]
	}
	wide, ranked := 50, slices.ContainsFunc(ts, func(t *game.Tank) bool { return t.Rank != "" })
	if ranked = ranked && float64(f.W) > 64*f.adv; ranked {
		wide = 62
	}
	x, y := panel(f, wide, len(ts)+8+extra, title)
	y += f.lead * 2
	row := func(i int, a, rank, kind, b, c, d string, hue int) {
		if ranked {
			a = fmt.Sprintf("%-15s%-12s", a, rank)
		}
		f.Text(x+f.adv*3, y+f.lead*float64(i), fmt.Sprintf("%-15s%-8s%6s%7s%8s", a, kind, b, c, d), hue, 0)
	}
	row(1, "Name", "Rank", "Tank", "Kills", "Deaths", "Score", Red)
	for i, t := range ts {
		hue := Green
		if t == me {
			hue = White
		}
		row(i+3, t.Name, t.Rank, t.Class.String(), strconv.Itoa(t.Kills), strconv.Itoa(t.Deaths), strconv.Itoa(t.Points), hue)
	}
	if w.Over > 0 {
		status = "Next round in " + strconv.Itoa(int(math.Ceil(w.Over))) + "   " + nextTank(me)
	}
	if extra > 0 {
		for i, m := range w.Medals {
			hue := Green
			if m.Name == me.Name {
				hue = White
			}
			line := fmt.Sprintf("%-15s%-13s%16s", m.Title, m.Name, m.Detail)
			if ranked { // the columns of the table above
				line = fmt.Sprintf("%-15s%-20s%21s", m.Title, m.Name, m.Detail)
			}
			f.Text(x+f.adv*3, y+f.lead*float64(len(ts)+4+i), line, hue, 0)
		}
	}
	f.Text(x+f.adv*3, y+f.lead*float64(len(ts)+4+extra), status, Red, 0)
}

// panel draws an empty framed box with a title and returns its corner.
func panel(f *Frame, wide, lines int, title string) (x, y float64) {
	wd, h := f.adv*float64(wide), f.lead*float64(lines)
	x, y = (float64(f.W)-wd)/2, math.Max(0, (float64(f.H)-h)*.55)
	x, y = math.Floor(x/2)*2, math.Floor(y/4)*4 // line up with the character grid
	f.Box(x, y, wd, h)
	m := f.lead / 3
	for _, l := range [][4]float64{{m, m, wd - m, m}, {m, h - m, wd - m, h - m}, {m, m, m, h - m}, {wd - m, m, wd - m, h - m}} {
		f.Line(x+l[0], y+l[1], x+l[2], y+l[3], Red, 1)
	}
	f.Text(x+f.adv*3, y+f.lead, title, White, 0)
	return x, y
}

func highScores(f *Frame, w *game.World, me *game.Tank, ui UI) {
	top := ui.Scores
	x, y := panel(f, 44, max(1, len(top))+6, "High scores")
	for i, h := range top {
		hue := Green
		if h.Key == ui.Key && (h.Key != "" || h.Name == me.Name) { // as the scores are kept
			hue = White
		}
		f.Text(x+f.adv*3, y+f.lead*float64(i+3), fmt.Sprintf("%2d  %-16s%17d", i+1, h.Name, h.Points), hue, 0)
	}
	if len(top) == 0 {
		f.Text(x+f.adv*3, y+f.lead*3, "None yet", Green, 0)
	}
	foot := "Best single round"
	if w.Over > 0 {
		foot = "Next round in " + strconv.Itoa(int(math.Ceil(w.Over))) + "   " + nextTank(me)
	}
	f.Text(x+f.adv*3, y+f.lead*float64(max(1, len(top))+4), foot, Red, 0)
}

// ownRecord shows what this player has done over all visits.
func ownRecord(f *Frame, ui UI) {
	rows, foot := [][2]string{}, ""
	if r := ui.Record; r != nil {
		share := func(n, of int, unit string) string {
			if of == 0 {
				return "-"
			}
			if unit == "%" {
				return strconv.Itoa(n*100/of) + " of 100"
			}
			return strconv.FormatFloat(float64(n)/float64(of), 'f', 2, 64)
		}
		rows = [][2]string{{"Rounds", strconv.Itoa(r.Rounds)}, {"Wins", strconv.Itoa(r.Wins)}, {"Kills", strconv.Itoa(r.Kills)},
			{"Deaths", strconv.Itoa(r.Deaths)}, {"Kills per death", share(r.Kills, r.Deaths, "")},
			{"Shots that hit", share(r.Hits, r.Shots, "%")}, {"Flags captured", strconv.Itoa(r.Captures)}, {"Best round", strconv.Itoa(r.Best)},
			{"Best streak", strconv.Itoa(r.Streak)}, {"Longest shot", strconv.Itoa(r.Longest)}, {"Challenges done", strconv.Itoa(r.Dailies)}}
		rank, missing := r.Rank()
		rows = append([][2]string{{"Rank", rank}}, rows...)
		if missing > 0 {
			rows = slices.Insert(rows, 1, [2]string{"To the next rank", strconv.Itoa(missing)})
		}
		now := time.Now()
		c := scores.Today(now)
		foot = c.Text + ": " + strconv.Itoa(r.Progress(now)) + "/" + strconv.Itoa(c.Goal)
	} else if ui.Keys {
		foot = "Make an SSH key to keep a record"
	} else {
		foot = "This server keeps no records"
	}
	x, y := panel(f, 44, len(rows)+6, "Your record")
	for i, r := range rows {
		f.Text(x+f.adv*3, y+f.lead*float64(i+3), fmt.Sprintf("%-20s%16s", r[0], r[1]), Green, 0)
	}
	f.Text(x+f.adv*3, y+f.lead*float64(len(rows)+4), foot, Red, 0)
}

// ControlsScreen is the UI.Screen that lists the keys.
const ControlsScreen = 4

// controls lists the keys, also for windows too small to show them all the time.
func controls(f *Frame, class game.Class) {
	rows := [][2]string{{"W S or up down", "Drive"}, {"A D or left right", "Turn"}, {"Space", "Fire"},
		{"E", class.Spec().Ability.String()}, {"C", "Choose next tank"},
		{"R", "Ping, in teams"},
		{"Tab", "Scores and keys"}, {"B", "Beeps"}, {"Esc twice", "Quit"}}
	x, y := panel(f, 44, len(rows)+6, "Controls")
	for i, r := range rows {
		f.Text(x+f.adv*3, y+f.lead*float64(i+3), fmt.Sprintf("%-20s%s", r[0], r[1]), Green, 0)
	}
	f.Text(x+f.adv*3, y+f.lead*float64(len(rows)+4), "Esc closes this", Red, 0)
}

func (v *View) burst(b game.Burst) {
	dx, dz, t := game.Wrap(b.X-v.x), game.Wrap(b.Z-v.z), b.Age
	if b.Spark {
		p := v.cam(V3{dx, b.Y - v.y, dz})
		in, out := t*3, .3+t*5
		for i := 0; i < 8; i++ {
			s, c := math.Sincos(float64(i) * math.Pi / 4)
			v.seg(V3{p[0] + c*in, p[1] + s*in, p[2]}, V3{p[0] + c*out, p[1] + s*out, p[2]}, White, 1-t/game.SparkLife*.7)
		}
		return
	}
	v.wreck(b)
}

type chunk struct {
	s        Solid
	mid      V3
	sp, up   float64
	dir, rot float64
}

// chunks are what a tank breaks into: its own parts, and splinters.
var chunks = func() (out []chunk) {
	m := tanks[game.Standard]
	add := func(s Solid, sp, up, dir, rot float64) {
		var mid V3
		for _, p := range s.V {
			for j := range mid {
				mid[j] += p[j] / float64(len(s.V))
			}
		}
		out = append(out, chunk{s, mid, sp, up, dir, rot})
	}
	add(m.top[0], 3.5, 13, .6, 5)
	add(m.turret, 2.2, 10.5, 2.6, 2.6)
	add(m.gun, 6, 9, 4.2, 4)
	add(stack(ring(1.5, 1.5, 0, -2.9, -.2), ring(1.8, 1.8, .9, -3, -.2)), 4, 5.5, 5.4, 1.8)
	add(stack(ring(1.5, 1.5, 0, .2, 2.6), ring(1.8, 1.5, .9, .2, 1.8)), 4.4, 6.5, 1.6, -2.1)
	for i := range 8 {
		a := float64(i) * 2.4
		z := .5 + .3*float64(i%3)
		add(Solid{V: []V3{{-z, .6, -z}, {z, .9, -.2}, {0, 1.4, z}}, F: [][]int{{0, 1, 2}}}, 7+float64(i%4)*2.2, 8+float64(i*7%5)*1.6, a, 5+float64(i%3))
	}
	return out
}()

// wreck is a tank blowing up, all in lines like everything else.
func (v *View) wreck(b game.Burst) {
	dx, dz, t := game.Wrap(b.X-v.x), game.Wrap(b.Z-v.z), b.Age
	if o := v.cam(V3{dx, 0, dz}); o[2] < 2 {
		return
	}
	life := t / game.BurstLife
	if t < .28 { // rays from the middle, gone in a moment
		p := v.cam(V3{dx, b.Y + 1.4 - v.y, dz})
		for i := range 26 {
			s, c := math.Sincos(float64(i)/26*2*math.Pi + b.X)
			if s < .05 { // not into the ground
				continue
			}
			long := 1 + .55*float64(i*5%3)
			in, out := t*13*long, (1.2+t*19)*long
			if in < out {
				v.seg(V3{p[0] + c*in, math.Max(p[1]+s*in, -v.y), p[2]}, V3{p[0] + c*out, math.Max(p[1]+s*out, -v.y), p[2]}, Green, 1)
			}
		}
	}
	for i, k := range chunks {
		if v.f.W < 400 && i > 8 { // dots would only clump
			break
		}
		s, c := math.Sincos(k.dir + b.X)
		y := k.mid[1] + k.up*t - 9*t*t
		spin := t
		if y < .3 { // it lies where it fell
			land := (k.up + math.Sqrt(k.up*k.up+36*math.Max(0, k.mid[1]-.3))) / 18
			y, spin = .3, math.Min(t, land)
		}
		sa, ca := math.Sincos(k.rot * spin)
		sb, cb := math.Sincos(k.rot * .7 * spin)
		at := func(p V3) V3 {
			x, h, z := p[0]-k.mid[0], p[1]-k.mid[1], p[2]-k.mid[2]
			h, z = h*ca-z*sa, h*sa+z*ca
			x, h = x*cb-h*sb, x*sb+h*cb
			return v.cam(V3{dx + k.mid[0] + s*k.sp*spin + x, b.Y + math.Max(.05, y+h) - v.y, dz + k.mid[2] + c*k.sp*spin + z})
		}
		bright := math.Max(.4, 1.15-life*.8)
		for _, f := range k.s.F {
			for i := range f {
				if j := (i + 1) % len(f); f[i] < f[j] || len(f) == 3 {
					v.seg(at(k.s.V[f[i]]), at(k.s.V[f[j]]), Green, bright)
				}
			}
		}
	}
}

// dialSize is the radius of the radar.
func dialSize(f *Frame) float64 { return math.Max(13, float64(f.H)*.095) }

const carrying = "Take the flag to your base"

// statusLines are the warnings in the top left, and what else is worth knowing.
func statusLines(w *game.World, me *game.Tank) (alerts, notes []string) {
	switch w.Rules.Mode {
	case "ctf":
		if w.Carries(me) {
			alerts = append(alerts, carrying)
		}
		if me.Team > 0 && !w.Flags[me.Team-1].Home {
			alerts = append(alerts, "Your flag is gone")
		}
	case "hill":
		if w.Holder == game.Contested {
			alerts = append(alerts, "Hill contested")
		}
	}
	if w.Missile.Live && !w.Missile.Lost && w.Missile.Target == me.ID {
		alerts = append(alerts, "Missile incoming")
	}
	if w.InSmoke(me) && me.Dead <= 0 {
		alerts = append(alerts, "In smoke: you see no tanks")
	}
	if me.Blocked {
		alerts = append(alerts, "Motion blocked")
	}
	if me.Damage > 0 && me.Dead <= 0 {
		notes = append(notes, "Damaged: one more hit")
	}
	if me.Changing {
		notes = append(notes, "Next tank: "+me.Next.String())
	}
	return alerts, notes
}

func hud(f *Frame, v *View, w *game.World, me *game.Tank, help bool) {
	W, H := float64(f.W), float64(f.H)
	r := dialSize(f)
	x, y := W/2, r+f.lead*.6
	y0 := y // of its middle
	dial := make([]Pt, 48)
	for i := range dial {
		s, c := math.Sincos(float64(i) / 48 * 2 * math.Pi)
		dial[i] = Pt{x + c*r, y + s*r}
	}
	f.Fill(dial)
	f.Circle(x, y, r, Green)
	for i := 0; i < 4; i++ {
		s, c := math.Sincos(float64(i) * math.Pi / 2)
		f.Line(x+s*r, y-c*r, x+s*r*.82, y-c*r*.82, Green, 1)
	}
	for _, a := range []float64{-.55, .55} {
		f.Line(x, y, x+math.Sin(a)*r, y-math.Cos(a)*r, Green, .5)
	}
	s, c := math.Sincos(w.Time * 1.6)
	f.Line(x, y, x+s*r, y-c*r, Green, .5)

	reach := 115.0
	if me.Boost[game.Radar] > 0 {
		reach = 215 // all of the arena
	}
	blip := func(o V3, hue int) {
		if d := math.Hypot(o[0], o[2]); d > reach { // objectives stay on the rim
			o[0], o[2] = o[0]*reach/d, o[2]*reach/d
		}
		bx, by, n := x+o[0]/reach*r, y-o[2]/reach*r, min(5, max(2, f.W/100))
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				f.plot(int(bx)+i-n/2, int(by)+j-n/2, hue, 1)
			}
		}
	}
	// level marks what is well above or below us, such as on a bridge.
	level := func(o V3, y float64, hue int) {
		if math.Abs(y-me.Y) < 3 {
			return
		}
		up := 1.0
		if y < me.Y {
			up = -1
		}
		bx, by, q := x+o[0]/reach*r, y0-o[2]/reach*r, 3.0
		tip := by - up*q*2.2
		f.Line(bx-q, tip+up*q*.8, bx, tip, hue, 1)
		f.Line(bx, tip, bx+q, tip+up*q*.8, hue, 1)
	}
	for _, t := range w.Tanks {
		if t == me || t.Dead > 0 {
			continue
		}
		o := v.cam(V3{game.Wrap(t.X - me.X), 0, game.Wrap(t.Z - me.Z)})
		if math.Hypot(o[0], o[2]) < reach {
			if !game.Hostile(me, t) {
				blip(o, White)
				level(o, t.Y, White)
			} else {
				blip(o, Red)
				level(o, t.Y, Red)
				if t.Streak >= game.BountyStreak && math.Mod(w.Time, .8) < .55 { // an ace worth a bounty
					bx, by, q := x+o[0]/reach*r, y-o[2]/reach*r, 4.5
					f.Line(bx, by-q, bx+q, by, Red, 1)
					f.Line(bx+q, by, bx, by+q, Red, 1)
					f.Line(bx, by+q, bx-q, by, Red, 1)
					f.Line(bx-q, by, bx, by-q, Red, 1)
				}
			}
		}
	}
	place := func(px, pz float64) V3 { return v.cam(V3{game.Wrap(px - me.X), 0, game.Wrap(pz - me.Z)}) }
	for _, p := range w.Pickups {
		if game.Dist(p.X, p.Z, me.X, me.Z) < reach { // a small cross
			o := place(p.X, p.Z)
			px, py, q := x+o[0]/reach*r, y-o[2]/reach*r, 2.5
			f.Line(px-q, py, px+q, py, White, 1)
			f.Line(px, py-q, px, py+q, White, 1)
			level(o, p.Y, White)
		}
	}
	m := f.adv * 2
	switch w.Rules.Mode {
	case "ctf":
		for i, g := range w.Flags {
			blip(place(g.X, g.Z), sideHue(i+1, me))
		}
	case "hill":
		blip(place(0, 0), holderHue(w, me))
	}
	if w.Missile.Live && math.Mod(w.Time, .3) < .2 { // it flickers, unlike tanks
		o := v.cam(V3{game.Wrap(w.Missile.X - me.X), 0, game.Wrap(w.Missile.Z - me.Z)})
		if math.Hypot(o[0], o[2]) < reach {
			blip(o, Red)
		}
	}
	alerts, notes := statusLines(w, me)
	v.edges(w, me)
	bottomLeft, bottomTop := gauges(f, me)
	if help {
		left, top := helpLines(f, me, bottomTop)
		bottomLeft, bottomTop = math.Min(left, bottomLeft), top
	}
	for i, a := range alerts {
		hue := Red
		if a == carrying && math.Mod(w.Time, .8) < .4 { // it pulses
			hue = White
		}
		f.Text(m, f.lead*float64(i+1), a, hue, 0)
	}
	for i, n := range notes {
		f.Text(m, f.lead*float64(len(alerts)+i+1), n, White, 0)
	}
	if me.Team > 0 {
		for team := 1; team <= 2; team++ {
			f.Text(W/2, y+r+f.lead*(float64(team)-.4), w.Rules.TeamName(team)+"  "+strconv.Itoa(w.TeamScore(team)), sideHue(team, me), .5)
		}
	}
	f.Text(W-m, f.lead, "Score "+strconv.Itoa(me.Points), White, 1)
	for _, p := range w.Pings {
		if p.Team == me.Team {
			o := place(p.X, p.Z)
			if d := math.Hypot(o[0], o[2]); d > reach {
				o[0], o[2] = o[0]*reach/d, o[2]*reach/d
			}
			// A small square that blinks.
			px, py, q := x+o[0]/reach*r, y-o[2]/reach*r, 4.0
			if math.Mod(p.Age, .6) < .4 {
				f.Line(px-q, py-q, px+q, py-q, White, 1)
				f.Line(px-q, py+q, px+q, py+q, White, 1)
				f.Line(px-q, py-q, px-q, py+q, White, 1)
				f.Line(px+q, py-q, px+q, py+q, White, 1)
			}
		}
	}
	feed := slices.DeleteFunc(slices.Clone(w.Feed), func(n game.Notice) bool { return n.Team != 0 && n.Team != me.Team })
	base := H
	for _, n := range feed {
		if m+f.adv*float64(len(n.Text)+1) > bottomLeft { // no room beside the gauges
			base = bottomTop
		}
	}
	for i, n := range feed {
		f.Text(m, base-f.lead*float64(len(feed)-i+1), n.Text, Green, 0)
	}
}

// helpLines lists the keys above the gauges, in small letters. It gives their
// left and top.
func helpLines(f *Frame, me *game.Tank, bottom float64) (left, top float64) {
	defer f.letters(f.big)
	f.letters(0)
	lines := []string{"WASD drive   Space fire   E " + me.Class.Spec().Ability.String(), "C tank   Tab scores and keys   B beep   Esc quit"}
	if me.Team > 0 {
		lines[0] += "   R ping"
	}
	wide := f.adv * float64(max(len(lines[0]), len(lines[1]))+4)
	if wide > float64(f.W) {
		return float64(f.W), bottom // Tab shows them too
	}
	top = bottom - f.lead*3
	for i, l := range lines {
		f.Text(float64(f.W)/2, top+f.lead*float64(i), l, Green, .5)
	}
	return (float64(f.W) - wide) / 2, top - f.lead/2
}

// gunsight shows where the gun points; it rises and falls with it.
func gunsight(f *Frame, v *View, t *game.Tank, lock bool) {
	W, H, x := float64(f.W), float64(f.H), float64(f.W)/2
	mid := math.Max(H*.33, math.Min(H*.75, v.horizon-t.Rise*v.focal))
	if v.zoomed { // the edge of a scope, and marks along its middle
		w, h, long := H*.42, H*.27, H*.06
		for _, sx := range []float64{-1, 1} {
			for _, sy := range []float64{-1, 1} {
				f.Line(x+sx*w, mid+sy*h, x+sx*(w-long), mid+sy*h, Green, .8)
				f.Line(x+sx*w, mid+sy*h, x+sx*w, mid+sy*(h-long), Green, .8)
			}
			for i := 1; i <= 4; i++ {
				at := x + sx*(H*.1+float64(i)*H*.06)
				f.Line(at, mid-H*.008, at, mid+H*.008, Green, .8)
			}
		}
	}
	if ready := t.Ready(); ready < 1 { // a bar that fills up while reloading
		w, y := H*.07, mid+H*.225
		f.Line(x-w, y, x+w, y, Green, .4)
		f.Line(x-w, y, x-w+2*w*ready, y, White, 1)
		f.Line(x-w, y-H*.006, x-w, y+H*.006, White, 1)
		f.Line(x+w, y-H*.006, x+w, y+H*.006, White, 1)
	}

	hue, a, b, wd, tilt := Green, H*.07, H*.2, W*.045, .55
	if lock {
		hue, a, wd, tilt = White, H*.145, W*.032, .8
	}
	for _, s := range []float64{-1, 1} {
		cy := mid + s*a
		f.Line(x, cy, x, mid+s*b, hue, 1)
		f.Line(x-wd, cy, x+wd, cy, hue, 1)
		for _, q := range []float64{-1, 1} {
			ex := wd
			if lock {
				ex = wd * .75
			}
			f.Line(x+q*wd, cy, x+q*ex, mid+s*a*tilt, hue, 1)
		}
	}
}

// leadPip marks where to aim ahead of a moving target seen through a Lancer's scope.
func leadPip(f *Frame, v *View, w *game.World, me *game.Tank) {
	if !v.zoomed {
		return
	}
	var foe *game.Tank
	best := me.Class.Spec().Range
	for _, o := range w.Tanks {
		if !game.Hostile(me, o) || o.Dead > 0 {
			continue
		}
		c := v.cam(V3{game.Wrap(o.X - v.x), 0, game.Wrap(o.Z - v.z)})
		if c[2] > 5 && c[2] < best && math.Abs(c[0]/c[2]) < .35 && w.SeesTank(me, o) {
			foe, best = o, math.Hypot(c[0], c[2])
		}
	}
	if foe == nil {
		return
	}
	if vx, vz := w.Velocity(foe); math.Hypot(vx, vz) < 1 {
		return
	}
	x, y, z := w.Lead(me, foe)
	p := v.cam(V3{game.Wrap(x - v.x), y + 1.5 - v.y, game.Wrap(z - v.z)})
	if p[2] < near {
		return
	}
	at := v.project(p)
	r := math.Max(4, float64(f.H)*.014)
	for i := range 4 {
		s0, c0 := math.Sincos(float64(i) * math.Pi / 2)
		s1, c1 := math.Sincos(float64(i+1) * math.Pi / 2)
		f.Line(at.X+c0*r, at.Y+s0*r, at.X+c1*r, at.Y+s1*r, White, .9)
	}
}

func sortFar(items []item) {
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.d, a.d) })
}

// edges points at enemies and a missile that are out of view.
func (v *View) edges(w *game.World, me *game.Tank) {
	f := v.f
	W, H := float64(f.W), float64(f.H)
	point := func(x, z float64, n int) {
		o := v.cam(V3{game.Wrap(x - me.X), 0, game.Wrap(z - me.Z)})
		d, b := math.Hypot(o[0], o[2]), math.Atan2(o[0], o[2])
		if d > 115 || math.Abs(b) < math.Atan(W/2/v.focal) {
			return
		}
		side := math.Copysign(1, b)
		// Further down the edge the more it is behind, and larger when near.
		y, q := H*(.42+.4*(math.Abs(b)-.6)/(math.Pi-.6)), H*(.03-.012*d/115)
		for i := range n {
			tip := W/2 + side*(W/2-H*.025-float64(i)*q*.8)
			if n == 1 {
				f.fill([]Pt{{tip, y}, {tip - side*q, y - q}, {tip - side*q, y + q}}, Red*Levels+2)
			}
			f.Line(tip, y, tip-side*q, y-q, Red, 1)
			f.Line(tip, y, tip-side*q, y+q, Red, 1)
		}
	}
	if me.Dead > 0 {
		return
	}
	for _, t := range w.Tanks {
		if t != me && t.Dead <= 0 && game.Hostile(me, t) {
			point(t.X, t.Z, 1)
		}
	}
	if w.Missile.Live && !w.Missile.Lost && w.Missile.Target == me.ID {
		point(w.Missile.X, w.Missile.Z, 3)
	}
}

// gauges are the ability and what else is running, along the bottom. It gives
// their left and top.
func gauges(f *Frame, me *game.Tank) (left, top float64) {
	if me.Dead > 0 {
		return float64(f.W), float64(f.H)
	}
	type gauge struct {
		name string
		k    float64 // how full
		hue  int
		wide float64 // in letters
		on   bool    // running now
	}
	spec := me.Class.Spec()
	ability := gauge{"E " + spec.Ability.String(), 1, White, 17, false}
	if me.Active > 0 && spec.Lasts > 0 {
		ability.name = spec.Ability.String() + " " + strconv.Itoa(int(math.Ceil(me.Active)))
		ability.k, ability.on = math.Min(1, me.Active/spec.Lasts), true
	} else if me.Cool > 0 {
		ability.k, ability.hue = 1-math.Min(1, me.Cool/spec.Cooldown), Green
	}
	list := []gauge{ability}
	if me.Shield > 0 {
		list = append(list, gauge{"Shield", 1, White, 12, false})
	}
	for i, left := range me.Boost {
		if left > 0 {
			list = append(list, gauge{game.Kind(i).String(), math.Min(1, left/game.PickupTime[i]), White, 12, false})
		}
	}
	total := 0.0
	for _, g := range list {
		total += g.wide * f.adv
	}
	left, top = (float64(f.W)-total)/2, math.Round(float64(f.H)-f.lead*2.2)
	at := left
	for _, g := range list {
		x, y, long := math.Round(at+f.adv*.75), top+f.cap*1.7, f.adv*(g.wide-1.5)
		at += g.wide * f.adv
		f.Text(x+long/2, top, g.name, g.hue, .5)
		thick := 1
		if g.on {
			thick = 3
		}
		f.Line(x, y, x+long, y, Green, .4)
		for d := range thick {
			f.Line(x, y+float64(d), x+long*g.k, y+float64(d), g.hue, .8)
		}
	}
	return left - f.adv, top - f.lead/2
}
