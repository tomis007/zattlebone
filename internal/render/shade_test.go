package render

import (
	"math"
	"testing"
	"zattlebone/internal/game"
)

// A face that stands still keeps its shade while the player turns. One whose light
// is exactly at a limit would flicker, as its rounding changes with every heading.
func TestShadesHoldStill(t *testing.T) {
	v := NewView(NewFrame(414, 236), 0, 0, 0, 0)
	faces := 0
	check := func(what string, parts []Solid, a float64) {
		s, c := math.Sincos(a)
		for _, p := range parts {
			for _, f := range p.F {
				if len(f) < 3 {
					continue
				}
				var u, w V3
				for j := range u {
					u[j], w[j] = p.V[f[1]][j]-p.V[f[0]][j], p.V[f[2]][j]-p.V[f[0]][j]
				}
				n := V3{u[1]*w[2] - u[2]*w[1], u[2]*w[0] - u[0]*w[2], u[0]*w[1] - u[1]*w[0]}
				l := v.light(V3{n[0]*c + n[2]*s, n[1], n[2]*c - n[0]*s})
				faces++
				for _, limit := range []float64{bright, dim} {
					if math.Abs(math.Abs(l)-limit) < 1e-6 { // the normal may point inwards
						t.Errorf("%s: face %v has light %v", what, f, l)
					}
				}
			}
		}
	}
	for _, arena := range []string{"valley", "canyon", "city", "ring"} {
		w := game.NewWorld()
		w.Change(func(r *game.Rules) { r.Arena = arena })
		for _, b := range builtIn(w.Land) {
			check(arena, []Solid{b.part}, 0)
		}
		for _, o := range w.Obstacles {
			check(arena, models[o.Shape], o.A)
		}
	}
	if faces < 100 {
		t.Errorf("only %d faces", faces)
	}
}
