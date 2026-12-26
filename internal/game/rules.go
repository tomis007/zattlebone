package game

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Rules are chosen when the server starts, or by an admin.
type Rules struct {
	Mode  string // one of Modes
	CPU   string // easy, normal, hard or adaptive
	Win   int    // kills, captures or seconds to win a round; 0 plays forever
	Arena string // always this one; empty takes turns
}

// Modes are the kinds of game.
var Modes = []string{"ffa", "teams", "coop", "ctf", "hill"}

// DefaultWin is the usual Win for a mode.
func DefaultWin(mode string) int {
	switch mode {
	case "ctf":
		return 3
	case "hill":
		return 60
	}
	return 10
}

// HasTeams reports whether tanks have sides.
func (r Rules) HasTeams() bool { return r.Mode != "ffa" && r.Mode != "" }

// ResultsTime is how many seconds the results screen lasts.
const ResultsTime = 12.0

// Check reports the first setting that makes no sense.
func (r Rules) Check() error {
	if !slices.Contains(Modes, r.Mode) {
		return fmt.Errorf("unknown mode %q: use %s", r.Mode, strings.Join(Modes, ", "))
	}
	if r.Arena != "" && findArena(r.Arena) < 0 {
		var names []string
		for _, a := range Arenas {
			names = append(names, strings.ToLower(a.Name))
		}
		return fmt.Errorf("unknown arena %q: use %s", r.Arena, strings.Join(names, ", "))
	}
	switch r.CPU {
	case "easy", "normal", "hard", "adaptive":
	default:
		return fmt.Errorf("unknown CPU skill %q: use easy, normal, hard or adaptive", r.CPU)
	}
	if r.Win < 0 {
		return fmt.Errorf("-win cannot be negative")
	}
	return nil
}

// Hostile reports whether a and b are enemies.
func Hostile(a, b *Tank) bool { return a != b && (a.Team == 0 || a.Team != b.Team) }

// TeamName is what a side is called on screen.
func (r Rules) TeamName(team int) string {
	if r.Mode == "coop" {
		return [...]string{"", "Players", "CPUs"}[team]
	}
	return "Team " + itoa(team)
}

// Goal is the number of kills that wins; teams share a larger one.
func (r Rules) Goal() int {
	if r.Mode == "teams" || r.Mode == "coop" {
		return r.Win * 2
	}
	return r.Win
}

// TeamKills is a side's total, including tanks that have left.
func (w *World) TeamKills(team int) (n int) {
	for _, t := range w.Tanks {
		if t.Team == team {
			n += t.Kills
		}
	}
	return n + w.gone[team]
}

// teamFor puts a new player on the side with fewer people.
func (w *World) teamFor() int {
	switch w.Rules.Mode {
	case "coop":
		return 1
	case "teams", "ctf", "hill":
		if w.count(2, false) < w.count(1, false) {
			return 2
		}
		return 1
	}
	return 0
}

func (w *World) count(team int, cpu bool) (n int) {
	for _, t := range w.Tanks {
		if t.Team == team && t.CPU == cpu {
			n++
		}
	}
	return n
}

// wantCPUs is how many computer tanks a side should have.
func (w *World) wantCPUs(team int) int {
	people := w.Players()
	if people == 0 {
		return 0
	}
	switch w.Rules.Mode {
	case "teams", "ctf", "hill": // even sides, at least two each
		side := max(2, w.count(1, false), w.count(2, false))
		return side - w.count(team, false)
	case "coop": // slightly outnumbered
		if team == 1 {
			return 0
		}
		return min(people+1, 8)
	}
	return max(0, minTanks-people)
}

// skill runs from 0 (easy) to 1 (hard).
func (w *World) skill() float64 {
	switch w.Rules.CPU {
	case "easy":
		return .1
	case "normal":
		return .45
	case "hard":
		return .95
	}
	// Adaptive: rises as the players do on average, so that one good player does
	// not make it hard for everyone.
	kills := 0
	for _, t := range w.Tanks {
		if !t.CPU {
			kills += t.Kills
		}
	}
	return math.Min(1, .15+.08*float64(kills)/float64(max(1, w.Players())))
}

// TeamScore is what counts towards winning: kills, captures or seconds held.
func (w *World) TeamScore(team int) int {
	switch w.Rules.Mode {
	case "ctf":
		return w.Captures[team]
	case "hill":
		return int(w.Held[team])
	}
	return w.TeamKills(team)
}

// Aim says in words how a round is won.
func (r Rules) Aim() string {
	n := itoa(r.Goal())
	switch {
	case r.Goal() == 0:
		return "Endless battle"
	case r.Mode == "ctf":
		return "First to " + n + " captures"
	case r.Mode == "hill":
		return "First to hold the hill " + n + " seconds"
	}
	return "First to " + n + " kills"
}

func (w *World) checkWin(t *Tank) {
	goal, have, name := w.Rules.Goal(), t.Kills, t.Name
	if t.Team > 0 {
		have, name = w.TeamScore(t.Team), w.Rules.TeamName(t.Team)
	}
	if goal == 0 || w.Over > 0 {
		return
	}
	if have < goal {
		near := goal - 1
		if w.Rules.Mode == "hill" {
			near = goal - 10
		}
		if !w.closing && near > 0 && (goal >= 5 || w.Rules.Mode == "ctf" && goal >= 2) && have >= near {
			w.closing = true
			w.announce(name+": match point", 3)
		}
		return
	}
	w.Over = ResultsTime
	w.Winner = name + " wins"
	if w.Rules.Mode == "coop" {
		w.Winner = name + " win"
	}
	w.Saucer.Live, w.Missile.Live = false, false
	w.Medals = w.medals()
	for _, o := range w.Tanks {
		o.Shot.Live = false
		w.record(o, o == t || t.Team > 0 && o.Team == t.Team)
	}
}

// Result is how one round, or the part of it that was played, went for someone.
type Result struct {
	Key, Name                                    string
	Class                                        Class
	Points, Kills, Deaths, Shots, Hits, Captures int
	Won                                          bool
	Streak, Longest                              int // the best of the round
	KillsBy                                      [len(specs)]int
}

// record reports a person's round, once.
func (w *World) record(t *Tank, won bool) {
	if w.OnResult == nil || t.CPU || t.saved {
		return
	}
	t.saved = true
	w.OnResult(Result{t.key, t.Name, t.Class, t.Points, t.Kills, t.Deaths, t.Shots, t.Hits, t.Captures, won, t.BestStreak, int(t.Longest), t.KillsBy})
	if w.Standing == nil || t.key == "" {
		return
	}
	was, done := t.Rank, t.dailies
	rank, dailies := w.Standing(t.key)
	t.Rank, t.dailies = rank, dailies
	for _, o := range w.Tanks { // someone may play twice with one key
		if o.key == t.key {
			o.Rank, o.dailies = rank, dailies
		}
	}
	if t.Rank != was {
		w.notify("%s is now a %s", t.Name, t.Rank)
	}
	if t.dailies > done {
		w.notify("%s did the daily challenge", t.Name)
	}
}

func (w *World) newRound() {
	next := (w.arena + 1) % len(Arenas)
	if w.Round == 0 {
		next = w.arena
	}
	if i := findArena(w.Rules.Arena); i >= 0 {
		next = i
	}
	w.setArena(next)
	w.Over, w.Winner, w.Round, w.closing = 0, "", w.Round+1, false
	w.Saucer.Live, w.Missile.Live = false, false
	w.saucerIn, w.missileIn, w.pickupIn = between(20, 40), between(40, 60), between(5, 12)
	w.gone, w.Bursts, w.Pickups, w.tape = [3]int{}, nil, nil, nil
	w.Smoke, w.Pings, w.Medals = nil, nil, nil
	w.resetObjectives()
	w.announce(w.Arena+": "+w.Rules.Aim(), 4)
	for _, t := range w.Tanks {
		t.Kills, t.Deaths, t.Points, t.Shots, t.Hits, t.Captures = 0, 0, 0, 0, 0, 0
		t.KillsBy = [len(specs)]int{}
		t.Streak, t.BestStreak, t.Longest, t.chain, t.Mark, t.Call = 0, 0, 0, 0, 0, Notice{}
		t.Shot, t.Dead, t.saved = Shot{}, 1, false
	}
	w.evenTeams()
	for _, t := range w.Tanks {
		w.spawn(t)
	}
}

// evenTeams moves people over when one side has at least two more than the
// other, as happens when some leave. Those who joined last go first. It expects
// a round that has not begun.
func (w *World) evenTeams() {
	if w.Rules.Mode == "coop" || !w.Rules.HasTeams() {
		return
	}
	moved := false
	for {
		from, to := 1, 2
		if w.count(2, false) > w.count(1, false) {
			from, to = 2, 1
		}
		if w.count(from, false)-w.count(to, false) < 2 {
			break
		}
		var last *Tank
		for _, t := range w.Tanks {
			if !t.CPU && t.Team == from && (last == nil || t.ID > last.ID) {
				last = t
			}
		}
		last.Team, moved = to, true
		last.call("You are now on " + w.Rules.TeamName(to))
		w.notify("%s is now on %s", last.Name, w.Rules.TeamName(to))
	}
	if moved {
		w.balance()
	}
}

// SwitchTeam moves a player to the other side, where they start afresh. What they
// did so far stays with the side they did it for.
func (w *World) SwitchTeam(name string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Rules.Mode == "coop" || !w.Rules.HasTeams() {
		return "", fmt.Errorf("only teams, ctf and hill have sides to switch")
	}
	i := slices.IndexFunc(w.Tanks, func(t *Tank) bool { return !t.CPU && strings.EqualFold(t.Name, name) })
	if i < 0 {
		return "", fmt.Errorf("no player has that name")
	}
	t := w.Tanks[i]
	from, to := t.Team, 3-t.Team
	w.dropFlag(t)
	w.gone[from] += t.Kills
	w.gone[to] -= t.Kills
	w.Pings = slices.DeleteFunc(slices.Clone(w.Pings), func(p Ping) bool { return p.By == t.ID })
	t.Team, t.Shot = to, Shot{}
	if w.Over <= 0 { // or the next round will do it
		w.spawn(t)
	}
	t.call("You are now on " + w.Rules.TeamName(to))
	w.notify("%s is now on %s", t.Name, w.Rules.TeamName(to))
	w.balance()
	return t.Name + " is now on " + w.Rules.TeamName(to), nil
}

func (w *World) announce(text string, seconds float64) { w.Banner = Notice{Text: text, Age: seconds} }

// Announce shows a line across every screen.
func (w *World) Announce(text string, seconds float64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.announce(text, seconds)
}

// SetCPU changes how good the computer tanks are, in the middle of a round.
func (w *World) SetCPU(skill string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.Rules
	r.CPU = skill
	if err := r.Check(); err != nil {
		return err
	}
	w.Rules = r
	return nil
}

// Change alters the rules and starts a new round under them.
func (w *World) Change(alter func(*Rules)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.Rules
	alter(&r)
	if err := r.Check(); err != nil {
		return err
	}
	for _, t := range w.Tanks {
		w.record(t, false)
	}
	people := slices.DeleteFunc(slices.Clone(w.Tanks), func(t *Tank) bool { return t.CPU })
	w.Rules, w.Tanks = r, nil
	for _, t := range people {
		t.Team = w.teamFor()
		w.Tanks = append(w.Tanks, t)
	}
	w.newRound()
	w.balance()
	return nil
}
