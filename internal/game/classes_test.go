package game

import (
	"sync"
	"testing"
)

func TestHeavyTakesTwoHits(t *testing.T) {
	w := &World{Tanks: []*Tank{{ID: 1, Name: "A"}, {ID: 2, Name: "B", Z: 30, Class: Heavy}}}
	a, b := w.Tanks[0], w.Tanks[1]
	shoot := func() {
		w.SetInput(1, Input{Fire: true})
		for range 30 {
			w.Step(1. / 30)
		}
	}
	shoot()
	if b.Deaths != 0 || b.Damage != 1 || a.Kills != 0 || a.Hits != 1 {
		t.Fatalf("first hit: %+v", b)
	}
	shoot()
	if b.Deaths != 1 || a.Kills != 1 {
		t.Fatal("second hit did not destroy it")
	}
	for b.Dead > 0 {
		w.Step(1. / 30)
	}
	if b.Damage != 0 {
		t.Error("came back damaged")
	}
}

func TestClassesDiffer(t *testing.T) {
	for _, c := range Classes {
		w := &World{Tanks: []*Tank{{ID: 1, Class: c}, {ID: 2, X: 140, Class: Scout}}}
		me, spec := w.Tanks[0], c.Spec()
		for range 30 {
			w.SetInput(1, Input{Drive: 1})
			w.Step(1. / 30)
		}
		if me.Z < spec.Speed*.98 || me.Z > spec.Speed*1.02 {
			t.Errorf("%s drove %.1f in a second", c, me.Z)
		}
		w.SetInput(1, Input{Fire: true})
		far := 0.0
		for w.Step(1. / 30); me.Shot.Live; w.Step(1. / 30) {
			far = me.Shot.Gone
		}
		if far < spec.Range-5 || far > spec.Range {
			t.Errorf("%s shot %.0f far", c, far)
		}
		if ClassNamed(c.String()) != c {
			t.Error("name of", c)
		}
	}
}

// Computer tanks use every class, and none is hopeless or unbeatable.
func TestClassesAreFair(t *testing.T) {
	t.Parallel()
	kills, deaths := map[Class]int{}, map[Class]int{}
	worlds := make([]*World, len(Arenas))
	var wg sync.WaitGroup
	for arena := range worlds { // at the same time, to be quick
		w := NewWorld()
		w.Rules = Rules{Mode: "ffa", CPU: "normal"}
		for i := range 8 {
			w.add("CPU-"+itoa(i), true, 0)
		}
		w.setArena(arena)
		worlds[arena] = w
		wg.Go(func() {
			for range 30 * 60 * 20 {
				w.Step(1. / 30)
			}
		})
	}
	wg.Wait()
	for _, w := range worlds {
		for _, k := range w.Tanks {
			kills[k.Class] += k.Kills
			deaths[k.Class] += k.Deaths
		}
	}
	for _, c := range Classes {
		ratio := float64(kills[c]) / float64(max(1, deaths[c]))
		t.Logf("%-8s %4d kills %4d deaths, ratio %.2f", c, kills[c], deaths[c], ratio)
		if ratio < .5 || ratio > 2 {
			t.Error("out of balance")
		}
	}
}
