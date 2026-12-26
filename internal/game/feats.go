package game

import (
	"strconv"
	"strings"
)

const (
	MarkTime     = .4  // that a hit marker shows
	callTime     = 2.5 // that a callout shows
	chainTime    = 8.0 // between kills that count as double, triple and so on
	streakMin    = 3   // that others hear about
	BountyStreak = 5   // worth a bounty to whoever ends it
	bountyPoints = 1500
	airPoints    = 500

	pingPause = 1.5 // between one player's pings
	PingLife  = 6.0
	pingRange = 120.0
)

// Ping is a place that someone points out to their side.
type Ping struct {
	X, Y, Z, Age float64
	Team, By     int
	Name         string
}

// Medal is an award at the end of a round.
type Medal struct{ Title, Name, Detail string }

// call shows a line to this player alone.
func (t *Tank) call(text string) { t.Call = Notice{Text: text, Age: callTime} }

// scoreHit notes a hit, for the marker on the sights.
func (t *Tank) scoreHit(kill bool) { t.Mark, t.MarkKill = MarkTime, kill }

// scoreKill counts streaks, and praises them.
func (w *World) scoreKill(t *Tank, distance float64) {
	t.Kills++
	t.KillsBy[t.Class]++
	t.Points += 1000
	t.Longest = max(t.Longest, distance)
	if t.Dead > 0 {
		return // its last shell: a streak is for one life
	}
	t.Streak++
	t.BestStreak = max(t.BestStreak, t.Streak)
	if w.Time-t.lastKill > chainTime {
		t.chain = 0
	}
	t.chain++
	t.lastKill = w.Time
	var praise []string
	if t.Call.Age == callTime && strings.HasPrefix(t.Call.Text, "Bounty") {
		praise = append(praise, t.Call.Text) // for this same kill
	}
	if t.Shot.Air {
		t.Points += airPoints
		praise = append(praise, "Airborne +"+itoa(airPoints))
	}
	switch {
	case t.chain == 2:
		praise = append(praise, "Double kill")
	case t.chain == 3:
		praise = append(praise, "Triple kill")
	case t.chain > 3:
		praise = append(praise, "Multi kill x"+itoa(t.chain))
	case t.Streak >= streakMin:
		praise = append(praise, itoa(t.Streak)+" in a row")
	}
	if len(praise) > 0 {
		t.call(strings.Join(praise, ", "))
	}
	if t.Streak == streakMin || t.Streak > 0 && t.Streak%5 == 0 {
		w.notify("%s has %d in a row", t.Name, t.Streak)
	}
}

// endStreak is for when a tank is destroyed.
func (w *World) endStreak(t *Tank, by source) {
	if t.Streak >= streakMin {
		w.notify("%s ended a streak of %d", by.name, t.Streak)
	}
	if t.Streak >= BountyStreak {
		if killer := w.Find(by.id); killer != nil && Hostile(killer, t) {
			killer.Points += bountyPoints
			killer.Cool = 0
			killer.call("Bounty +" + itoa(bountyPoints))
		}
	}
	t.Streak, t.chain = 0, 0
}

// medals are the best feats of the round. The first of equals wins.
func (w *World) medals() (out []Medal) {
	award := func(title string, least float64, of func(*Tank) float64, detail func(*Tank) string) {
		var best *Tank
		most := least
		for _, t := range w.Tanks {
			if n := of(t); n >= least && (best == nil || n > most) {
				best, most = t, n
			}
		}
		if best != nil {
			out = append(out, Medal{title, best.Name, detail(best)})
		}
	}
	award("Most captures", 1, func(t *Tank) float64 { return float64(t.Captures) }, func(t *Tank) string { return itoa(t.Captures) })
	award("Best streak", 2, func(t *Tank) float64 { return float64(t.BestStreak) }, func(t *Tank) string { return itoa(t.BestStreak) + " in a row" })
	award("Longest shot", 1, func(t *Tank) float64 { return t.Longest }, func(t *Tank) string { return itoa(int(t.Longest)) + " units" })
	award("Sharpshooter", .01, func(t *Tank) float64 {
		if t.Shots < 5 {
			return 0
		}
		return float64(t.Hits) / float64(t.Shots)
	}, func(t *Tank) string { return strconv.Itoa(t.Hits) + " of " + strconv.Itoa(t.Shots) + " hit" })
	return out
}

// Point pings the place where the player's gun points, for their side.
func (w *World) Point(id int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.Find(id)
	switch {
	case t == nil || t.Dead > 0:
	case t.Team == 0:
		t.call("Pings are for teams")
	case t.pinged == 0 || w.Time-t.pinged >= pingPause:
		t.pinged = max(w.Time, 1e-9)
		p, _ := w.trace(t, w.aimed(t), pingRange)
		w.ping(Ping{X: p.X, Y: w.Land.Floor(p.X, p.Z, p.Y), Z: p.Z, Team: t.Team, By: t.ID, Name: t.Name})
	}
}

// ping adds a ping in place of the player's last one.
func (w *World) ping(p Ping) {
	kept := w.Pings[:0:0]
	for _, o := range w.Pings {
		if o.By != p.By {
			kept = append(kept, o)
		}
	}
	w.Pings = append(kept, p)
}
