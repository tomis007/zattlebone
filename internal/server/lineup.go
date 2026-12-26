package server

import (
	"slices"
	"sync"
)

// lineup decides who gets in next when the game is full. When a place comes free
// it is kept for the first in line, who then chooses a tank as anyone does.
type lineup struct {
	mu      sync.Mutex
	max     int
	playing func() int // how many are in the game now
	waiting []*guest
	kept    map[*guest]bool // those who have a place kept for them
}

// spot is how things stand for one guest.
type spot struct {
	full  bool // nobody new gets in without waiting
	kept  bool // a place is kept for this guest
	place int  // in the line, from 1; 0 if not in it
	keeps int  // places kept for anyone
	line  []*guest
	names []string // of those in line now, as their names can change
}

func newLineup(max int, playing func() int) *lineup {
	return &lineup{max: max, playing: playing, kept: map[*guest]bool{}}
}

// advance keeps places that came free for the first in line. The caller holds
// the lock.
func (l *lineup) advance() (free int) {
	free = l.max - l.playing() - len(l.kept)
	for ; free > 0 && len(l.waiting) > 0; free-- {
		l.kept[l.waiting[0]] = true
		l.waiting = slices.Delete(l.waiting, 0, 1)
	}
	return free
}

// join calls enter, which puts a guest in the game, if it is their turn.
func (l *lineup) join(g *guest, enter func() bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if free := l.advance(); free <= 0 && !l.kept[g] {
		return false
	}
	delete(l.kept, g)
	return enter()
}

// wait puts a guest at the end of the line, unless they are in it already.
func (l *lineup) wait(g *guest) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.kept[g] && !slices.Contains(l.waiting, g) {
		l.waiting = append(l.waiting, g)
	}
}

// leave takes a guest out of the line, and gives up a place kept for them.
func (l *lineup) leave(g *guest) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.kept, g)
	l.waiting = slices.DeleteFunc(l.waiting, func(w *guest) bool { return w == g })
}

func (l *lineup) look(g *guest) spot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return spot{full: l.advance() <= 0, kept: l.kept[g], keeps: len(l.kept),
		place: slices.Index(l.waiting, g) + 1, line: slices.Clone(l.waiting)}
}
