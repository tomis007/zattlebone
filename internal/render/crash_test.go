package render

import (
	"math"
	"math/rand/v2"
	"testing"
	"zattlebone/internal/game"
)

// Nothing may crash or hang, whatever is drawn wherever. What an absurd number
// becomes as a whole one depends on the processor, so this matters most on x86.
func TestAbsurdShapes(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	odd := []float64{0, -1, .5, 1e9, -1e9, 1e300, -1e300, math.Inf(1), math.Inf(-1), math.NaN(), math.MaxInt64, math.MinInt64}
	f := NewFrame(300, 180)
	at := func() float64 {
		if r.IntN(3) == 0 {
			return odd[r.IntN(len(odd))]
		}
		return math.Round(r.Float64()*800-250) / 2
	}
	for range 100000 {
		P := make([]Pt, r.IntN(6))
		for i := range P {
			P[i] = Pt{at(), at()}
		}
		f.fill(P, uint8(r.IntN(16)))
	}
	for range 20000 { // lines come from project, which gives no such numbers
		n := func() float64 { return (r.Float64() - .5) * math.Pow(10, r.Float64()*7) }
		f.Line(n(), n(), n(), n(), r.IntN(3), r.Float64())
	}
}

// Every mode, arena, tank, screen and window size, with random play.
func TestEverythingDraws(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	sizes := [][2]int{{1, 1}, {2, 1}, {1, 90}, {266, 1}, {20, 5}, {40, 12}, {80, 23}, {100, 29}, {120, 39}, {162, 49}, {189, 54}, {190, 54}, {207, 59}, {249, 74}, {250, 74}, {266, 79}}
	for _, mode := range []string{"ffa", "teams", "coop", "ctf", "hill"} {
		for i, arena := range []string{"valley", "canyon", "city", "ring"} {
			w := game.NewWorld()
			w.Change(func(r *game.Rules) { r.Mode, r.Arena, r.Win = mode, arena, 3 })
			var ids []int
			for _, c := range game.Classes {
				id, _, _ := w.JoinAs("longnameplayer", "", c)
				ids = append(ids, id)
			}
			for step := range 400 {
				for _, id := range ids {
					w.SetInput(id, game.Input{Drive: r.IntN(3) - 1, Turn: r.IntN(3) - 1, Fire: r.IntN(9) == 0, Ability: r.IntN(30) == 0})
				}
				if r.IntN(40) == 0 {
					w.Point(ids[r.IntN(len(ids))])
				}
				w.Step(.05)
				if step%5 != 0 {
					continue
				}
				size := sizes[(step/5+i)%len(sizes)]
				f := NewFrame(size[0]*2, size[1]*4)
				s := w.Snapshot()
				me := s.Find(ids[step/5%len(ids)])
				Render(f, s, me, UI{Screen: step / 5 / 7 % (ControlsScreen + 1), Help: step%2 == 0, Note: "Still there?"})
				RenderTitle(f, s, "ANN", UI{Class: me.Class, Screen: step / 5 % 2 * ControlsScreen})
			}
		}
	}
}
