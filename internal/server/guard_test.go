package server

import (
	"testing"
	"time"
)

func TestGuard(t *testing.T) {
	g, now := NewGuard(), time.Now()
	for i := range strikeLimit {
		if g.Blocked("203.0.113.9", now) {
			t.Fatal("blocked too soon")
		}
		if g.Strike("203.0.113.9", now) != (i == strikeLimit-1) {
			t.Fatal("wrong moment to block")
		}
		g.Strike("192.168.1.5", now)
		g.Strike("127.0.0.1", now)
	}
	if !g.Blocked("203.0.113.9", now) || g.Blocked("192.168.1.5", now) || g.Blocked("127.0.0.1", now) || g.Blocked("203.0.113.8", now) {
		t.Error("wrong addresses blocked")
	}
	later := now.Add(blockFor + time.Second)
	if g.Forget(later); g.Blocked("203.0.113.9", later) || len(g.seen) != 0 {
		t.Error("block did not end")
	}
	if ipGroup("2001:db8::1") != ipGroup("2001:db8::ffff") || ipGroup("::ffff:1.2.3.4") != "1.2.3.4" {
		t.Error("address grouping")
	}
}

func TestBlockCannotBeReplaced(t *testing.T) {
	g, now := NewGuard(), time.Now()
	for range strikeLimit {
		g.Strike("203.0.113.9", now)
	}
	later := now.Add(strikeWindow + time.Minute)
	g.Strike("203.0.113.9", later)
	if !g.Blocked("203.0.113.9", later) {
		t.Error("another strike lifted the block")
	}
}

func TestVisitLimit(t *testing.T) {
	g, now := NewGuard(), time.Now()
	allowed, logged := 0, 0
	for range 500 {
		ok, first := g.Visit("203.0.113.9", now)
		if ok {
			allowed++
		}
		if first {
			logged++
		}
	}
	if allowed != visitLimit || logged != 1 {
		t.Errorf("allowed %d, logged %d", allowed, logged)
	}
	if ok, _ := g.Visit("203.0.113.9", now.Add(2*time.Minute)); !ok {
		t.Error("never let back in")
	}
}
