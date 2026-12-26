package server

import (
	"testing"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/term"
)

func TestControls(t *testing.T) {
	now := time.Now()
	c := NewControls(true)
	keys, _, _ := term.ParseInput([]byte("\x1b[119;1:1u\x1b[97;1:1u"))
	for _, k := range keys {
		c.Handle(k, now)
	}
	c.Input(now)
	if in := c.Input(now.Add(time.Second)); in.Drive != 1 || in.Turn != -1 {
		t.Errorf("held keys lost: %+v", in)
	}
	c.Handle(term.Key{Name: "w", Release: true}, now)
	if in := c.Input(now); in.Drive != 0 || in.Turn != -1 {
		t.Errorf("release: %+v", in)
	}
	c = NewControls(false)
	c.Handle(term.Key{Name: "w"}, now)
	c.Input(now)
	if in := c.Input(now.Add(time.Minute)); in.Drive != 1 {
		t.Error("W should latch without key releases")
	}
	c.Handle(term.Key{Name: "s"}, now)
	if in := c.Input(now); in.Drive != 0 {
		t.Error("S should stop first")
	}
	for name, stop := range map[string]func(){"release all": c.ReleaseAll, "park": c.Park} {
		c.Handle(term.Key{Name: "w"}, now)
		stop()
		if in := c.Input(now.Add(time.Second)); in.Drive != 0 && name == "release all" {
			t.Error(name, "leaves it driving")
		}
		if in := c.Input(now.Add(time.Second)); in.Drive != 0 {
			t.Error(name, "leaves it latched")
		}
	}
}

// Without key releases, a key held down must not stop turning before it repeats.
func TestTurningWithoutReleases(t *testing.T) {
	d, at := term.Key{Name: "d"}, time.Now()
	after := func(c *Controls, ms int) game.Input { return c.Input(at.Add(time.Duration(ms) * time.Millisecond)) }
	c := NewControls(false)
	c.Handle(d, at)
	if in := after(c, 100); in.Turn != 1 || in.Slow {
		t.Errorf("at first: %+v", in)
	}
	if in := after(c, 300); in.Turn != 1 || !in.Slow {
		t.Errorf("before it repeats: %+v", in)
	}
	if in := after(c, 700); in.Turn != 0 {
		t.Errorf("it was only a tap: %+v", in)
	}
	for _, ms := range []int{1000, 1300, 1330, 1360} { // held: repeats after 300 ms
		c.Handle(d, at.Add(time.Duration(ms)*time.Millisecond))
	}
	if in := after(c, 1400); in.Turn != 1 || in.Slow {
		t.Errorf("held: %+v", in)
	}
	if in := after(c, 1500); in.Turn != 0 {
		t.Errorf("let go: %+v", in)
	}
	c.Handle(d, at.Add(3*time.Second))
	after(c, 3000)
	if in := after(c, 3400); in.Turn != 0 {
		t.Errorf("a tap glides for longer than this keyboard takes to repeat: %+v", in)
	}
	c.Handle(d, at.Add(5*time.Second))
	after(c, 5000)
	c.Handle(term.Key{Name: "space"}, at.Add(5200*time.Millisecond))
	if in := after(c, 5210); in.Turn != 0 || !in.Fire {
		t.Errorf("firing must steady the aim: %+v", in)
	}
}
