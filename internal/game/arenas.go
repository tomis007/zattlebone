package game

import (
	"math"
	"strings"
)

// Arena is a layout of ground, levels and obstacles. All leave the middle and both bases free, for
// the hill and the flags.
type Arena struct {
	Name      string
	Obstacles []Obstacle
	Levels    []Level
	Ramps     []Ramp
	Rough     float64 // how hilly the open ground is
}

// Arenas are played in this order, one each round.
var Arenas = []Arena{
	{"Valley", []Obstacle{
		{Pyramid, -23, 44, .3, 0}, {Cube, 27, 52, .5, 0}, {Low, -38, 78, .2, 0}, {Pyramid, 17, 84, .7, 0},
		{Cube, -44, 100, .9, 0}, {Low, -15, 21, .35, 0}, {Pyramid, 60, 10, .1, 0}, {Cube, -62, -14, .4, 0},
		{Low, 30, -40, .8, 0}, {Pyramid, -20, -58, .2, 0}, {Cube, 75, -80, .6, 0}, {Low, -90, 60, .3, 0},
		{Pyramid, 100, 90, .5, 0}, {Cube, 5, -110, .1, 0}, {Pyramid, -110, -90, .9, 0}, {Low, 95, 40, .2, 0},
		{Dome, -72, -62, 0, 0}, {Silo, -72, 100, 0, 0}, {Silo, -78, 104, 0, 0}, {Tower, 132, 5, .3, 0},
		{Rock, 26, 16, .4, 0}, {Rock, -48, 24, 1.2, 0}, {Rock, 60, -30, 2, 0}, {Tower, -14, 128, .7, 0},
		{Crate, 117, 54, .3, 0}, {Dome, 110, -50, 0, 0},
	}, []Level{
		{60, 60, 11, 9, 0, 5}, {85, 60, 14, 4, 4.4, 5}, {110, 60, 11, 9, 0, 5},
		{-112, 10, 14, 14, 0, 4}, {-119, 10, 5, 5, 4, 7},
		{38, -90, 10, 8, 0, 5},
	}, []Ramp{
		{60, 51, 0, -1, 5}, {110, 69, 0, 1, 5}, {-98, 10, 1, 0, 4}, {-108, -4, 0, -1, 4},
		{28, -90, -1, 0, 5}, {48, -90, 1, 0, 5},
	}, 1},
	{"Canyon", canyon(), []Level{ // two bridges over the walls
		{0, 26, 58, 4, 4.9, 5.5}, {66, 26, 8, 8, 0, 5.5}, {-66, 26, 8, 8, 0, 5.5},
		{0, -26, 58, 4, 4.9, 5.5}, {66, -26, 8, 8, 0, 5.5}, {-66, -26, 8, 8, 0, 5.5},
	}, []Ramp{
		{66, 34, 0, 1, 5.5}, {-66, 34, 0, 1, 5.5}, {66, -34, 0, -1, 5.5}, {-66, -34, 0, -1, 5.5},
	}, .6},
	{"City", city(), []Level{ // raised roads
		{0, 50, 84, 4.5, 4.9, 5.5}, {50, -50, 4.5, 40, 4.9, 5.5}, {-50, -50, 4.5, 40, 4.9, 5.5},
	}, []Ramp{
		{84, 50, 1, 0, 5.5}, {-84, 50, -1, 0, 5.5}, {50, -10, 0, 1, 5.5}, {50, -90, 0, -1, 5.5},
		{-50, -10, 0, 1, 5.5}, {-50, -90, 0, -1, 5.5},
	}, .3},
	{"Ring", ringed(), []Level{ // the hill is a real one
		{0, 0, 14, 14, 0, 4}, {80, 30, 9, 9, 0, 5}, {-80, -30, 9, 9, 0, 5},
	}, []Ramp{
		{14, 0, 1, 0, 4}, {-14, 0, -1, 0, 4}, {0, 14, 0, 1, 4}, {0, -14, 0, -1, 4},
		{80, 21, 0, -1, 5}, {-80, -21, 0, 1, 5},
	}, .9},
}

var lands = func() (out []*Land) {
	for _, a := range Arenas {
		out = append(out, newLand(a))
	}
	return out
}()

// canyon has two broken walls either side of the middle.
func canyon() (o []Obstacle) {
	for _, x := range []float64{-40, 40} {
		for _, z := range []float64{-102, -52, 0, 52, 102} {
			for _, dz := range []float64{-7, 0, 7} {
				o = append(o, Obstacle{Shape: Cube, X: x, Z: z + dz})
			}
		}
	}
	return append(o, Obstacle{Low, 0, 38, .4, 0}, Obstacle{Low, 0, -38, .4, 0}, Obstacle{Pyramid, 95, 25, .2, 0},
		Obstacle{Pyramid, -95, -25, .2, 0}, Obstacle{Pyramid, 95, -75, .6, 0}, Obstacle{Pyramid, -95, 75, .6, 0},
		Obstacle{Rock, 20, 92, .5, 0}, Obstacle{Rock, -20, -92, 1.5, 0}, Obstacle{Rock, 80, 70, 2.5, 0}, Obstacle{Rock, -80, -70, .9, 0},
		Obstacle{Tower, 112, -20, .2, 0}, Obstacle{Tower, -112, 20, .2, 0}, Obstacle{Dome, 125, 110, 0, 0}, Obstacle{Silo, -125, -110, 0, 0})
}

// city is a grid of blocks with long straight streets.
func city() (o []Obstacle) {
	kinds := []Shape{Cube, Low, Silo, Cube, Tower, Dome, Cube, Crate}
	for i := range 6 {
		for j := range 6 {
			o = append(o, Obstacle{Shape: kinds[(i*3+j*5)%len(kinds)], X: float64(i)*50 - 125, Z: float64(j)*50 - 125})
		}
	}
	return o
}

// ringed is an inner and an outer circle, mostly of pyramids.
func ringed() (o []Obstacle) {
	for i := range 8 {
		s, c := math.Sincos((float64(i) + .5) * math.Pi / 4)
		o = append(o, Obstacle{Shape: []Shape{Pyramid, Rock}[i%2], X: s * 47, Z: c * 47, A: float64(i) * .3})
	}
	for i := range 12 {
		s, c := math.Sincos(float64(i) * math.Pi / 6)
		o = append(o, Obstacle{Shape: []Shape{Cube, Silo, Pyramid, Dome, Low, Tower}[i%6], X: s * 118, Z: c * 118, A: float64(i) * .5})
	}
	return o
}

func findArena(name string) int {
	for i, a := range Arenas {
		if strings.EqualFold(a.Name, name) {
			return i
		}
	}
	return -1
}
