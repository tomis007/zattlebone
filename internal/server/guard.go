package server

import (
	"net/netip"
	"sync"
	"time"
)

const (
	strikeLimit  = 3
	strikeWindow = 5 * time.Minute
	blockFor     = time.Hour
	visitLimit   = 20 // connections a minute
)

// Guard blocks addresses that keep doing things players never do.
type Guard struct {
	mu   sync.Mutex
	seen map[string]*record
}

type record struct {
	strikes int
	since   time.Time
	blocked time.Time // until when

	visits int // connections since first
	first  time.Time
}

// isHome reports whether a group is this computer or the home network.
func isHome(group string) bool {
	if a, err := netip.ParseAddr(group); err == nil {
		return a.IsLoopback() || a.IsPrivate()
	}
	p, err := netip.ParsePrefix(group)
	return err == nil && (p.Contains(netip.IPv6Loopback()) || p.Addr().IsPrivate() || p.Addr().IsLinkLocalUnicast())
}

func (g *Guard) record(group string) *record {
	r := g.seen[group]
	if r == nil {
		r = &record{}
		g.seen[group] = r
	}
	return r
}

// Visit counts a new connection. Addresses that connect too often are turned
// away; first is true once a minute, so that it can be logged without a flood.
func (g *Guard) Visit(group string, now time.Time) (ok, first bool) {
	if isHome(group) {
		return true, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.record(group)
	if now.Sub(r.first) > time.Minute {
		r.visits, r.first = 0, now
	}
	r.visits++
	return r.visits <= visitLimit, r.visits == visitLimit+1
}

func NewGuard() *Guard { return &Guard{seen: map[string]*record{}} }

// Strike notes bad behaviour and reports whether it just caused a block.
// This computer and the home network are never blocked.
func (g *Guard) Strike(group string, now time.Time) bool {
	if isHome(group) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.record(group)
	if now.Before(r.blocked) {
		return false // the block stands, and must not be replaced
	}
	if now.Sub(r.since) > strikeWindow {
		r.strikes, r.since = 0, now
	}
	r.strikes++
	if r.strikes == strikeLimit {
		r.blocked = now.Add(blockFor)
		return true
	}
	return false
}

// Block refuses an address until then, whatever it is.
func (g *Guard) Block(group string, until time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.record(group).blocked = until
}

// Clear lifts every block.
func (g *Guard) Clear() {
	g.mu.Lock()
	defer g.mu.Unlock()
	clear(g.seen)
}

func (g *Guard) Blocked(group string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.seen[group]
	return r != nil && now.Before(r.blocked)
}

// Forget drops old records, so the list cannot grow for ever.
func (g *Guard) Forget(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, r := range g.seen {
		if now.After(r.blocked) && now.Sub(r.since) > strikeWindow && now.Sub(r.first) > time.Minute {
			delete(g.seen, k)
		}
	}
}
