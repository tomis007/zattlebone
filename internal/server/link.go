package server

import "time"

const (
	// Each frame asks the terminal for a reply. Allowing only a few unanswered
	// frames keeps slow links from building up lag; distant but fast ones are
	// allowed more, so they still run at full speed. How many follows from the
	// rate at which replies come, so what does not fit never waits in a queue.
	maxInFlight = 4
	spare       = 3 // more than the link holds, to find out if it can do better

	// How often a link that lags this much is measured afresh, in case the route
	// changed.
	lagLow  = 50 * time.Millisecond
	recheck = 20 * time.Second
)

// link watches how quickly a terminal answers, and paces the frames.
type link struct {
	sent      []ping
	next      int           // number of the next ping
	best, lag time.Duration // quickest reply, and smoothed delay beyond it
	checked   time.Time
	draining  bool // letting the queue empty, to measure the bare link

	rate    float64   // replies a second
	replies int       // since
	since   time.Time // then
}

type ping struct {
	seq   int
	at    time.Time
	clean bool // sent into an empty queue
}

// ready reports whether another frame may be sent. It is asked for every frame.
func (l *link) ready(fps int) bool {
	if l.draining {
		return len(l.sent) == 0
	}
	return len(l.sent) < l.limit(fps)
}

// send notes a frame and returns its number, from 1 to span.
func (l *link) send(now time.Time, span int) int {
	l.next = l.next%span + 1
	l.sent = append(l.sent, ping{l.next, now, l.draining})
	l.draining = false
	return l.next
}

// pong handles a reply. Replies to forgotten frames are ignored, and earlier
// frames whose replies never came are given up on.
func (l *link) pong(seq int, now time.Time) bool {
	for i, p := range l.sent {
		if p.seq != seq {
			continue
		}
		l.sent = append(l.sent[:0], l.sent[i+1:]...)
		rtt := now.Sub(p.at)
		if l.best == 0 || rtt < l.best {
			l.best = rtt
		} else if p.clean {
			l.lag = max(0, l.lag-(rtt-l.best))
			l.best = rtt
		}
		l.lag += (rtt - l.best - l.lag) / 8
		l.count(now)
		return true
	}
	return false
}

// count measures the rate of replies. It believes a better one at once, and a
// worse one, which may be only a hiccup, little by little.
func (l *link) count(now time.Time) {
	l.replies++
	d := now.Sub(l.since).Seconds()
	if d < .25 {
		return
	}
	if r := float64(l.replies) / d; r > l.rate {
		l.rate = r
	} else {
		l.rate += (r - l.rate) / 4
	}
	l.replies, l.since = 0, now
}

func (l *link) limit(fps int) int {
	fits := int(l.best.Seconds() * min(l.rate, float64(fps)))
	return max(maxInFlight, min(fps/2, fits+spare)) // half a second at most
}

// remeasure lets the queue of a lagging link empty now and then.
func (l *link) remeasure(now time.Time) {
	if l.checked.IsZero() {
		l.checked = now
	}
	if l.lag > lagLow && now.Sub(l.checked) > recheck {
		l.checked, l.draining = now, true
	}
}
