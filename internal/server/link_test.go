package server

import (
	"testing"
	"time"
)

// drive runs a link for some seconds with a fixed reply time.
func drive(l *link, now *time.Time, seconds int, rtt time.Duration) {
	type due struct {
		n  int
		at time.Time
	}
	var flying []due
	for range seconds * 30 {
		*now = now.Add(time.Second / 30)
		for len(flying) > 0 && !flying[0].at.After(*now) {
			l.pong(flying[0].n, flying[0].at)
			flying = flying[1:]
		}
		if l.ready(30) {
			l.remeasure(*now)
			flying = append(flying, due{l.send(*now, 80), now.Add(rtt)})
		}
	}
	for _, d := range flying {
		l.pong(d.n, d.at)
	}
}

func TestLinkLimit(t *testing.T) {
	now := time.Now()
	far := &link{}
	drive(far, &now, 20, 200*time.Millisecond)
	if far.limit(30) < 8 {
		t.Errorf("far link: limit %d", far.limit(30))
	}
}

// Moving to a slower but uncongested route must not count as lag for ever.
func TestLinkSlowerRoute(t *testing.T) {
	now := time.Now()
	l := &link{}
	drive(l, &now, 10, 20*time.Millisecond)
	drive(l, &now, 180, 200*time.Millisecond)
	if l.lag > lagLow || l.best < 190*time.Millisecond {
		t.Errorf("best %v, lag %v", l.best, l.lag)
	}
}

func TestLatePongs(t *testing.T) {
	now := time.Now()
	l := &link{}
	old := l.send(now, 80)
	l.sent = nil // given up on after a stall
	now = now.Add(3 * time.Second)
	fresh := l.send(now, 80)
	if l.pong(old, now.Add(time.Millisecond)) || l.best != 0 {
		t.Error("an old reply was matched to a new frame")
	}
	if !l.pong(fresh, now.Add(200*time.Millisecond)) || l.best != 200*time.Millisecond {
		t.Error("best", l.best)
	}
}

// narrow runs a distant link that can only carry so many frames a second, and
// returns the frames that arrived and the delay in the last few seconds.
func narrow(l *link, now *time.Time, seconds, fps int, perSecond float64, rtt time.Duration) (rate float64, delay time.Duration) {
	type due struct {
		n        int
		sent, at time.Time
	}
	var flying []due
	free, frames := *now, 0
	end := now.Add(time.Duration(seconds) * time.Second)
	for now.Before(end) {
		*now = now.Add(time.Second / time.Duration(fps))
		for len(flying) > 0 && !flying[0].at.After(*now) {
			d := flying[0]
			l.pong(d.n, d.at)
			if flying = flying[1:]; end.Sub(d.at) < 5*time.Second {
				frames++
				delay = max(delay, d.at.Sub(d.sent))
			}
		}
		if !l.ready(fps) {
			continue
		}
		l.remeasure(*now)
		if free.Before(*now) {
			free = *now
		}
		free = free.Add(time.Duration(float64(time.Second) / perSecond))
		flying = append(flying, due{l.send(*now, 200), *now, free.Add(rtt)})
	}
	return float64(frames) / 5, delay
}

func TestLinkPace(t *testing.T) {
	for _, c := range []struct {
		name      string
		perSecond float64 // frames the link can carry
		rate      float64 // wanted
		lag       time.Duration
	}{
		{"wide", 500, 29, 20 * time.Millisecond},
		{"narrow", 22, 19, 200 * time.Millisecond},
		{"very narrow", 10, 9, 450 * time.Millisecond},
	} {
		now, l := time.Now(), &link{}
		const rtt = 150 * time.Millisecond
		rate, delay := narrow(l, &now, 20, 30, c.perSecond, rtt)
		t.Logf("%s: %.0f frames a second, delay %v", c.name, rate, delay)
		if rate < c.rate || delay > rtt+c.lag {
			t.Errorf("%s: too slow", c.name)
		}
	}
}
