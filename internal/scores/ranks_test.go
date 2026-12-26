package scores

import (
	"testing"
	"time"
)

func TestRanks(t *testing.T) {
	for kills, want := range map[int]string{0: "Recruit", 9: "Recruit", 10: "Private", 70: "Sergeant", 9999: "General"} {
		if got, _ := (Record{Kills: kills}).Rank(); got != want {
			t.Errorf("%d kills: %s", kills, got)
		}
	}
	if _, missing := (Record{Kills: 4}).Rank(); missing != 60 {
		t.Error("missing", missing)
	}
}

func TestDailyChallenges(t *testing.T) {
	now := time.Date(2026, 12, 25, 23, 0, 0, 0, time.UTC)
	for range challenges {
		c := Today(now)
		round := Record{KillsWith: map[string]int{"Scout": 5, "Heavy": 5, "Lancer": 5}, Kills: 15, Hits: 25, Streak: 4, Longest: 80, Best: 10000}
		var r Record
		r.advance(round, now)
		r.advance(round, now)
		if r.Dailies != 1 || r.Progress(now) != c.Goal {
			t.Errorf("%s: done %d times, progress %d", c.Text, r.Dailies, r.Progress(now))
		}
		now = now.Add(2 * time.Hour) // past midnight
		if r.Progress(now) != 0 || Today(now).Text == c.Text {
			t.Error("the next day is the same")
		}
		now = now.Add(22 * time.Hour)
	}
}
