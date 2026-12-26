package game

import "strings"

// Class is a type of tank.
type Class int

const (
	Standard Class = iota
	Scout
	Heavy
	Lancer
)

// Classes in the order the selection screen shows them.
var Classes = []Class{Scout, Standard, Heavy, Lancer}

// Spec is what sets a class apart. Distances are units, times seconds.
type Spec struct {
	Name           string
	Speed, Reverse float64
	Turn           float64 // radians a second
	Shell          float64 // speed
	Range          float64
	Reload         float64
	Hits           int     // to destroy it
	Radius         float64 // that shells must come within
	muzzle         float64 // from the tank's centre to the gun's tip
	Ability        Ability
	Lasts          float64 // of the ability
	Cooldown       float64 // from one use to the next
}

var specs = [...]Spec{
	Standard: {"Standard", 14, 9, .9, 75, 120, .5, 1, 2.6, 4, Smoke, 0, 15},
	Scout:    {"Scout", 19, 12, 1.25, 75, 80, .5, 1, 2.2, 3, Dash, .7, 8},
	Heavy:    {"Heavy", 9.5, 6.5, .6, 65, 120, 1.2, 2, 3.1, 4, Guard, 3, 12},
	Lancer:   {"Lancer", 12, 8, .65, 120, 150, 1.5, 1, 2.5, 5.5, Zoomed, 4, 8},
}

func (c Class) Spec() Spec     { return specs[c] }
func (c Class) String() string { return specs[c].Name }

// ClassNamed finds a class; unknown names give Standard.
func ClassNamed(name string) Class {
	for _, c := range Classes {
		if strings.EqualFold(c.String(), name) {
			return c
		}
	}
	return Standard
}

// cpuClass is the one fewest computer tanks have, so that all are seen.
func (w *World) cpuClass() Class {
	var used [len(specs)]int
	for _, t := range w.Tanks {
		if t.CPU {
			used[t.Class]++
		}
	}
	start := int(w.nextID) // differs from round to round
	best := Classes[start%len(Classes)]
	for i := range Classes {
		if c := Classes[(start+i)%len(Classes)]; used[c] < used[best] {
			best = c
		}
	}
	return best
}
