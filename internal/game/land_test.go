package game

import (
	"math"
	"testing"
	"time"
)

func inArena(name string, tanks ...*Tank) *World {
	w := NewWorld()
	w.events = false
	w.setArena(findArena(name))
	w.Tanks, w.nextID = tanks, len(tanks)
	return w
}

func drive(w *World, t *Tank, seconds float64) {
	for range int(seconds * 30) {
		w.SetInput(t.ID, Input{Drive: 1})
		w.Step(1. / 30)
	}
}

func TestRampLedgeAndWall(t *testing.T) {
	up := &Tank{ID: 1, X: 60, Z: 30} // the ramp of the Valley's first platform
	w := inArena("Valley", up)
	drive(w, up, 2)
	if math.Abs(up.Y-5) > .01 || up.Z < 51 {
		t.Fatalf("not up the ramp: %.1f at %.1f", up.Y, up.Z)
	}
	drive(w, up, 2) // over the far edge
	if up.Z < 70 || up.Y > 2 || up.Y < -2 {
		t.Errorf("did not drop off: %.1f at %.1f", up.Y, up.Z)
	}
	wall := &Tank{ID: 1, X: 66, Z: 40} // beside the ramp
	w = inArena("Valley", wall)
	drive(w, wall, 3)
	if !wall.Blocked || wall.Z > 51 || wall.Y > 1 {
		t.Errorf("went through the wall: %.1f at %.1f", wall.Y, wall.Z)
	}
}

func TestBridgeOverAndUnder(t *testing.T) {
	over, under := &Tank{ID: 1, X: 60, Z: 26, Y: 5.5, A: -math.Pi / 2}, &Tank{ID: 2, X: 14, Z: 8}
	w := inArena("Canyon", over, under)
	for range 30 * 4 {
		w.SetInput(1, Input{Drive: 1})
		if under.Z < 26 { // wait beneath it
			w.SetInput(2, Input{Drive: 1})
		} else {
			w.SetInput(2, Input{})
		}
		w.Step(1. / 30)
	}
	if over.Y != 5.5 || over.X > 8 {
		t.Errorf("over: %.1f at %.1f", over.Y, over.X)
	}
	if under.Y > 1 || under.Z < 26 || under.Blocked {
		t.Errorf("under: %.1f at %.1f", under.Y, under.Z)
	}
}

func TestShellsAndHeight(t *testing.T) {
	low, high := &Tank{ID: 1, Name: "A", X: 66, Z: 15}, &Tank{ID: 2, Name: "B", X: 66, Z: 52.5, Y: 5}
	w := inArena("Valley", low, high)
	w.Step(1. / 30)
	if !w.Locked(low) {
		t.Error("cannot aim up at the edge of a platform")
	}
	low.Z, high.Z = 38, 66 // close to the wall, its edge hides the far side
	if w.Locked(low) {
		t.Error("shoots through a platform")
	}
	// The highest and lowest ground hide what is behind them.
	w = inArena("Valley", low, high)
	hidden := 0
	for x := -150.0; x < 150; x += 10 {
		for z := -150.0; z < 150; z += 10 {
			if w.Land.built(x, z, 60) {
				continue
			}
			p, h := w.trace(nil, Shot{X: x, Y: w.Land.Ground(x, z) + ShellHeight, Z: z}, 60)
			if h.Wall && w.Land.solid(p.X, p.Y, p.Z) {
				hidden++
			}
		}
	}
	if hidden == 0 {
		t.Error("no hill ever stops a shell")
	}
}

// Every level of every arena can be reached, and so can the ground from it.
func TestWaysReachEverywhere(t *testing.T) {
	for i, a := range Arenas {
		at := time.Now()
		l := newLand(a)
		m := l.find()
		t.Logf("%s mapped in %v", a.Name, time.Since(at).Round(time.Millisecond))
		start := m.nearest(0, 75, 0)
		for _, v := range l.Levels {
			if v.Low == 4 {
				continue // a block on a platform, only to hide behind
			}
			n := m.nearest(v.X+v.W/2, v.Z, v.Top)
			if n < 0 || math.Abs(m.y[n]-v.Top) > 1 {
				t.Errorf("%s: no place on the level at %.0f,%.0f", a.Name, v.X, v.Z)
			} else if m.path(start, n) == nil || m.path(n, start) == nil {
				t.Errorf("%s: cannot reach the level at %.0f,%.0f and return", a.Name, v.X, v.Z)
			}
		}
		for n, ok := range m.ok[:waySide*waySide] {
			if x, z := wayPlace(n); ok && n%7 == i && m.path(start, n) == nil {
				t.Errorf("%s: %.0f,%.0f is shut in", a.Name, x, z)
			}
		}
	}
}

// Hiding up on a level does not save anyone from a computer tank.
func TestCPUsClimb(t *testing.T) {
	for _, a := range Arenas {
		for i, v := range a.Levels {
			if v.Low == 4 {
				continue
			}
			t.Run(a.Name+" "+itoa(i), func(t *testing.T) {
				t.Parallel()
				killed, climbed := 0, 0
				for run := range 6 {
					me := &Tank{ID: 1, Name: "A", X: v.X, Z: v.Z, Y: v.Top}
					w := inArena(a.Name, me)
					if v.X == -112 {
						me.X += 11
					}
					s, c := math.Sincos(float64(run))
					cpu := &Tank{ID: 2, CPU: true, X: Wrap(v.X + s*75), Z: Wrap(v.Z + c*75)}
					for w.Land.built(cpu.X, cpu.Z, 4) || w.Land.beside(cpu.X, cpu.Z, 0, 1) != nil {
						cpu.X = Wrap(cpu.X + 3)
					}
					w.Rules.CPU = "hard"
					w.Tanks = append(w.Tanks, cpu)
					high := false
					for range 30 * 60 {
						if w.Step(1. / 30); me.Deaths > 0 {
							killed++
							break
						}
						high = high || cpu.Y > v.Top-1
					}
					if high {
						climbed++
					}
				}
				t.Logf("%d of 6 killed, %d after climbing", killed, climbed)
				if killed < 4 {
					t.Error("safe up there")
				}
			})
		}
	}
}

// Nobody sinks into the ground, a wall or an obstacle, whatever happens.
func TestTanksStayOutside(t *testing.T) {
	for i, a := range Arenas {
		t.Run(a.Name, func(t *testing.T) {
			t.Parallel()
			w := NewWorld()
			w.Rules = Rules{Mode: "ffa", CPU: "normal", Arena: a.Name}
			w.setArena(i)
			for j := range 8 {
				w.add("CPU-"+itoa(j), true, 0)
			}
			high, steps := 0, 30*60*5
			for range steps {
				w.Step(1. / 30)
				for _, k := range w.Tanks {
					if k.Dead > 0 {
						continue
					}
					if w.Land.solid(k.X, k.Y+.2, k.Z) {
						t.Fatalf("%s is inside something at %.1f,%.1f,%.1f", k.Name, k.X, k.Y, k.Z)
					}
					if k.Y > w.Land.Ground(k.X, k.Z)+2 {
						high++
					}
				}
			}
			t.Logf("%.0f%% of the time up on something", float64(high)/float64(steps*8)*100)
		})
	}
}
