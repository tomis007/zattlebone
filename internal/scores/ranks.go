package scores

import "time"

// ranks and the experience each needs.
var ranks = []struct {
	name string
	from int
}{{"Recruit", 0}, {"Private", 100}, {"Corporal", 300}, {"Sergeant", 700}, {"Lieutenant", 1500},
	{"Captain", 3000}, {"Major", 6000}, {"Colonel", 12000}, {"General", 25000}}

// Experience adds up everything done so far, from before there were ranks too.
func (r Record) Experience() int {
	return r.Kills*10 + r.Captures*30 + r.Wins*50 + r.Dailies*100
}

// Rank is the title earned, and the experience still missing for the next: 0
// at the top.
func (r Record) Rank() (name string, missing int) {
	have := r.Experience()
	for i := len(ranks) - 1; i >= 0; i-- {
		if have < ranks[i].from {
			continue
		}
		if i+1 < len(ranks) {
			missing = ranks[i+1].from - have
		}
		return ranks[i].name, missing
	}
	return ranks[0].name, ranks[0].from - have
}

// Challenge is something to do in one day. All work in every mode.
type Challenge struct {
	Text string
	Goal int
	best bool // the best round counts, not the sum
	of   func(round Record) int
}

func with(tank string) func(Record) int {
	return func(r Record) int { return r.KillsWith[tank] }
}

var challenges = []Challenge{
	{"Destroy 15 tanks", 15, false, func(r Record) int { return r.Kills }},
	{"Destroy 5 tanks with a Scout", 5, false, with("Scout")},
	{"Destroy 4 tanks in one life", 4, true, func(r Record) int { return r.Streak }},
	{"Destroy 5 tanks with a Heavy", 5, false, with("Heavy")},
	{"Score 10000 in one round", 10000, true, func(r Record) int { return r.Best }},
	{"Destroy a tank 80 units away", 80, true, func(r Record) int { return r.Longest }},
	{"Destroy 5 tanks with a Lancer", 5, false, with("Lancer")},
	{"Hit 25 targets", 25, false, func(r Record) int { return r.Hits }},
}

func day(now time.Time) string { return now.UTC().Format(time.DateOnly) }

// Today is the challenge of the day, the same for everyone. Days change at
// midnight UTC.
func Today(now time.Time) Challenge {
	return challenges[now.Unix()/(24*60*60)%int64(len(challenges))]
}

// Progress is how far this player is with today's challenge.
func (r Record) Progress(now time.Time) int {
	if r.Day != day(now) {
		return 0
	}
	return min(r.Done, Today(now).Goal)
}

// advance counts a round towards the day's challenge.
func (r *Record) advance(round Record, now time.Time) {
	c := Today(now)
	if r.Day != day(now) {
		r.Day, r.Done = day(now), 0
	}
	was := r.Done
	if c.best {
		r.Done = max(r.Done, c.of(round))
	} else {
		r.Done += c.of(round)
	}
	if was < c.Goal && r.Done >= c.Goal {
		r.Dailies++
	}
}
