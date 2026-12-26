package render

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"zattlebone/internal/game"
)

func reds(f *Frame) (n int) {
	for _, p := range f.Pix {
		if p > Levels && p <= 2*Levels {
			n++
		}
	}
	return n
}

// The ground must not wipe out a tank that stands on it, nor bring one into
// view that something built hides.
func TestGroundDoesNotCoverTanks(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, a := range game.Arenas {
		w := game.NewWorld()
		w.Change(func(r *game.Rules) { r.Arena = strings.ToLower(a.Name) })
		looked, covered, shown := 0, 0, 0
		for looked < 400 {
			x, z, a, d := r.Float64()*300-150, r.Float64()*300-150, r.Float64()*6.28, 10+r.Float64()*50
			tx, tz := x+math.Sin(a)*d, z+math.Cos(a)*d
			y, ty := w.Land.Floor(x, z, 0), w.Land.Floor(tx, tz, 0)
			if w.Land.Shut(x, y, z) || w.Land.Shut(tx, ty, tz) {
				continue
			}
			looked++
			draw := func(ground, built bool) int {
				f := NewFrame(300, 180)
				v := NewView(f, x, y, z, a)
				var items []item
				if ground {
					v.cells(w.Land, func(it item) { items = append(items, it) })
				}
				dx, dz := game.Wrap(tx-x), game.Wrap(tz-z)
				items = append(items, item{d: math.Hypot(dx, dz) - 7, at: V3{dx, ty + 1 - v.y, dz}, draw: func() {
					v.hue = Red
					v.Tank(0, tx, ty, tz, 1)
					v.hue = Green
				}})
				if built {
					v.paint(w.Land, items)
				} else {
					sortFar(items)
					for i := range items {
						v.drawItem(&items[i])
					}
				}
				return reds(f)
			}
			all, open, alone := draw(true, true), draw(true, false), draw(false, true)
			if want := min(open, alone); want > 20 && all < want*8/10 {
				covered++
			}
			if all > alone*11/10+10 {
				shown++
			}
		}
		if covered > 4 || shown > 4 {
			t.Errorf("%s: of %d tanks, %d covered by ground, %d seen through walls", a.Name, looked, covered, shown)
		}
	}
}

func words(f *Frame) string {
	var b strings.Builder
	for i, c := range f.Cells {
		if i%(f.W/2) == 0 {
			b.WriteByte('\n')
		}
		b.WriteByte(max(c.Ch, ' '))
	}
	return b.String()
}

func TestHUDTextDoesNotCollide(t *testing.T) {
	w := game.NewWorld().Snapshot()
	w.Rules.Mode = "teams"
	me := &game.Tank{ID: 1, Name: "ANN", Team: 1, Class: game.Heavy, Call: game.Notice{Text: "Double kill"}}
	w.Tanks, w.Banner = []*game.Tank{me}, game.Notice{Text: "Welcome all"}
	news := "ALEXANDER-12 DESTROYED CHRISTOPHER1"
	w.Feed = []game.Notice{{Text: news}, {Text: news}}
	for _, size := range [][2]int{{160, 92}, {160, 100}, {160, 108}, {188, 160}, {240, 200}} {
		f := NewFrame(size[0], size[1])
		Render(f, w, me, UI{})
		got := words(f)
		for _, want := range []string{"TEAM 1", "TEAM 2", "DOUBLE KILL", "WELCOME ALL"} {
			if !strings.Contains(got, want) {
				t.Errorf("%v: no %q:%s", size, want, got)
			}
		}
		if strings.Count(got, news) != 2 {
			t.Errorf("%v: news covered:%s", size, got)
		}
	}
}

// Zoomed sights must stay on a target that is higher or lower.
func TestZoomedSightsFollowTheGun(t *testing.T) {
	for _, rise := range []float64{-.15, 0, .12} {
		w := game.NewWorld().Snapshot()
		w.Obstacles, w.Land = nil, nil
		me := &game.Tank{ID: 1, Class: game.Lancer, Active: 2, Rise: rise}
		w.Tanks = []*game.Tank{me}
		f := NewFrame(800, 480)
		v := battlefield(f, w, me)
		if at := v.horizon - rise*v.focal; at < 480*.33 || at > 480*.75 {
			t.Errorf("rise %.2f: the sights should be at %.0f", rise, at)
		}
	}
}

func TestSmokeHidesTheFlagToo(t *testing.T) {
	w := game.NewWorld().Snapshot()
	w.Rules.Mode, w.Obstacles, w.Land = "ctf", nil, nil
	me := &game.Tank{ID: 1, Team: 1}
	w.Tanks = []*game.Tank{me, {ID: 2, Team: 2, Z: 25}}
	w.Flags = [2]game.Flag{{Z: 25, Carrier: 2}, {Z: 140, Home: true}}
	white := func() (n int) {
		f := NewFrame(800, 480)
		battlefield(f, w, me)
		for _, p := range f.Pix {
			if p > 2*Levels {
				n++
			}
		}
		return n
	}
	plain := white()
	w.Smoke = []game.Cloud{{Z: 30, Age: 2}}
	if hidden := white(); hidden >= plain {
		t.Errorf("the flag shows: %d and %d", plain, hidden)
	}
}

func TestZoomLeadPipAndMissileDirection(t *testing.T) {
	w := game.NewWorld()
	w.Obstacles, w.Land = nil, nil
	a, _, _ := w.JoinAs("ann", "", game.Lancer)
	b, _, _ := w.JoinAs("bob", "", game.Scout)
	me, foe := w.Find(a), w.Find(b)
	w.Tanks = []*game.Tank{me, foe} // no CPU, which could be in the way
	me.Y, foe.Y = 0, 0
	me.X, me.Z, me.A, me.Active = 0, 0, 0, 3
	foe.X, foe.Z, foe.A, foe.Shield = 0, 80, math.Pi/2, 0
	w.SetInput(b, game.Input{Drive: 1})
	w.Step(.03)
	w.Missile = game.Missile{X: 0, Z: -60, Target: a, Live: true}
	snap := w.Snapshot()
	f := NewFrame(1000, 600)
	arrows := func() int { // red at the edges, low down as it comes from behind
		Render(f, snap, snap.Find(a), UI{})
		return count(f, Red, 0, 400, 100, 500) + count(f, Red, 900, 400, 1000, 500)
	}
	with := arrows()
	snap.Missile.Live = false
	if without := arrows(); with < without+50 {
		t.Errorf("missing arrows to the missile behind: %d and %d", with, without)
	}
	snap.Missile.Live = true
	// Moving target in zoom draws more white pixels (the lead diamond) than a still one.
	whites := func(snap *game.World) (n int) {
		vf := NewFrame(600, 360)
		Render(vf, snap, snap.Find(a), UI{})
		for _, p := range vf.Pix {
			if p > 2*Levels {
				n++
			}
		}
		return n
	}
	moving := whites(snap)
	w.SetInput(b, game.Input{})
	w.Step(.03)
	if still := whites(w.Snapshot()); moving <= still {
		t.Errorf("no lead mark drawn: moving %d, still %d", moving, still)
	}
}

func BenchmarkThreeClouds(b *testing.B) {
	w := game.NewWorld().Snapshot()
	me := &game.Tank{ID: 1, Z: -40}
	w.Tanks = []*game.Tank{me}
	w.Smoke = []game.Cloud{{X: -2, Z: -31, Age: 2}, {Z: -30, Age: 2}, {X: 2, Z: -31, Age: 2}}
	f := NewFrame(2983, 1748)
	for b.Loop() {
		Render(f, w, me, UI{})
	}
}
