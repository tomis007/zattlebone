package server

import (
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/term"
)

// Controls turns key events into held controls. Terminals that report key
// releases get true held keys. Others only repeat the last key pressed, so
// there W and S latch: S while moving forward stops, S again reverses. And a key
// held down looks like a tap until it starts to repeat, so after a tap on A or D
// the tank glides on slowly until then, rather than stop and start again.
type Controls struct {
	Releases bool
	held     map[string]bool
	tapped   map[string]bool
	until    map[string]time.Time
	glide    string        // A or D, if it may still be held
	pressed  time.Time     // when it, or its repeat, last came
	gap      time.Duration // between the last two of these
	delay    time.Duration // before this keyboard repeats, as far as known
	gear     int
}

func NewControls(releases bool) *Controls {
	return &Controls{Releases: releases, held: map[string]bool{}, tapped: map[string]bool{}, until: map[string]time.Time{}, delay: 500 * time.Millisecond}
}

func (c *Controls) Handle(k term.Key, now time.Time) {
	if k.Release {
		delete(c.held, k.Name)
		return
	}
	c.held[k.Name], c.tapped[k.Name] = true, true
	c.until[k.Name] = now.Add(150 * time.Millisecond)
	if !c.Releases {
		c.turn(k.Name, now)
		if k.Name == "w" {
			c.gear = min(1, c.gear+1)
		} else if k.Name == "s" {
			c.gear = max(-1, c.gear-1)
		}
	}
}

// turn follows A and D where there are no key releases. Any other key ends a glide,
// as a terminal only repeats the last one.
func (c *Controls) turn(name string, now time.Time) {
	if name != "a" && name != "d" {
		c.glide = ""
		return
	}
	gap := now.Sub(c.pressed)
	if name != c.glide {
		gap = time.Hour
	}
	if gap <= tapTurn { // repeating: stop soon after the last one
		c.until[name] = now.Add(max(90*time.Millisecond, min(2*gap, tapTurn)))
		if c.gap > tapTurn && c.gap < 800*time.Millisecond {
			c.delay = c.gap
		}
	}
	c.glide, c.pressed, c.gap = name, now, gap
}

// tapTurn is how long a tap on A or D turns at full speed.
const tapTurn = 150 * time.Millisecond

// ReleaseAll lets go of everything, the latched W or S too.
func (c *Controls) ReleaseAll() {
	clear(c.held)
	clear(c.tapped)
	clear(c.until)
	c.gear, c.glide = 0, ""
}

// Park undoes a latched W or S, for a tank that starts somewhere new.
func (c *Controls) Park() { c.gear = 0 }

func (c *Controls) Input(now time.Time) game.Input {
	on := func(k string) int {
		if c.tapped[k] || c.Releases && c.held[k] || !c.Releases && now.Before(c.until[k]) {
			return 1
		}
		return 0
	}
	in := game.Input{Drive: on("w") - on("s"), Turn: on("d") - on("a"), Fire: on("space") == 1, Ability: on("e") == 1}
	if !c.Releases {
		in.Drive = c.gear
		if in.Turn == 0 && c.glide != "" && c.gap > tapTurn && now.Sub(c.pressed) < c.delay+60*time.Millisecond {
			in.Turn, in.Slow = 1, true
			if c.glide == "a" {
				in.Turn = -1
			}
		}
	}
	clear(c.tapped)
	return in
}
