package game

import "math/rand/v2"

// Kind is what a pickup gives.
type Kind int

const (
	Armour Kind = iota // stops one hit
	Rapid              // faster shells, so the next can follow sooner
	Radar              // sees the whole arena
)

func (k Kind) String() string { return [...]string{"Armour", "Rapid fire", "Long radar"}[k] }

// PickupTime is how many seconds each kind lasts.
var PickupTime = [...]float64{30, 15, 30}

// Pickup lies in the open until a tank drives over it.
type Pickup struct {
	Kind       Kind
	X, Z, Left float64
	Y          float64
}

const (
	maxPickups = 3
	pickupLies = 45.0
	pickupRoom = 18.0 // from any obstacle, so that fetching it is a risk
	rapidSpeed = 1.8
)

func (w *World) stepPickups(dt float64) {
	if w.pickupIn -= dt; w.pickupIn <= 0 && len(w.Pickups) < maxPickups {
		w.pickupIn = between(10, 20)
		if x, y, z, ok := w.openPlace(); ok {
			w.Pickups = append(w.Pickups, Pickup{Kind(rand.IntN(len(PickupTime))), x, z, pickupLies, y})
		}
	}
	keep := w.Pickups[:0:0]
	for _, p := range w.Pickups {
		p.Left -= dt
		taken := false
		for _, t := range w.Tanks {
			if t.Dead <= 0 && t.touches(p.X, p.Y, p.Z) {
				t.Boost[p.Kind] = PickupTime[p.Kind]
				if p.Kind == Armour {
					t.Damage = 0
				}
				w.notify("%s got %s", t.Name, p.Kind)
				taken = true
				break
			}
		}
		if !taken && p.Left > 0 {
			keep = append(keep, p)
		}
	}
	w.Pickups = keep
}

// openPlace finds a spot away from obstacles, and within reach of a player. One
// in three is up on something, as a reason to climb.
func (w *World) openPlace() (x, y, z float64, ok bool) {
	t := w.anyPlayer()
	if t == nil {
		return 0, 0, 0, false
	}
	up := w.Land != nil && len(w.Land.Levels) > 0 && rand.IntN(3) == 0
next:
	for range 100 {
		x, z = Wrap(t.X+between(-90, 90)), Wrap(t.Z+between(-90, 90))
		if y = w.Land.Ground(x, z); up {
			v := w.Land.Levels[rand.IntN(len(w.Land.Levels))]
			x, y, z = v.X+between(-1, 1)*(v.W-2), v.Top, v.Z+between(-1, 1)*(v.D-2)
			if w.Land.wall(x, z, y) > 0 || Dist(t.X, t.Z, x, z) > 130 {
				continue
			}
		} else if w.Land.built(x, z, 5) {
			continue
		}
		for _, o := range w.Obstacles {
			if Dist(o.X, o.Z, x, z) < pickupRoom {
				continue next
			}
		}
		for _, o := range w.Tanks {
			if Dist(o.X, o.Z, x, z) < 25 {
				continue next
			}
		}
		return x, y, z, true
	}
	return 0, 0, 0, false
}
