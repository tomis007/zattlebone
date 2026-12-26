package game

import (
	"math"
	"testing"
)

// use presses the ability key for one step.
func use(w *World, id int) {
	w.SetInput(id, Input{Ability: true})
	w.Step(.03)
	w.SetInput(id, Input{})
}

// flat is a duel on empty ground, A facing B.
func flat(a, b Class) (*World, *Tank, *Tank) {
	w, s, t := duel("teams")
	w.Land, w.Obstacles = nil, nil
	s.Class, t.Class = a, b
	return w, s, t
}

func TestDash(t *testing.T) {
	w, a, _ := flat(Scout, Standard)
	a.A = math.Pi // away from B
	run := func() float64 {
		x, z := a.X, a.Z
		for range 20 {
			w.SetInput(1, Input{Drive: 1})
			w.Step(.03)
		}
		return Dist(x, z, a.X, a.Z)
	}
	slow := run()
	use(w, 1)
	if fast := run(); fast < slow*2 {
		t.Errorf("dash covers %.1f, driving %.1f", fast, slow)
	}
	run() // it is over by now
	if use(w, 1); a.Using(Dash) {
		t.Error("ready again at once")
	}
	w.Rules.Mode, w.Flags[1].Carrier, a.Cool = "ctf", a.ID, 0
	if use(w, 1); a.Using(Dash) {
		t.Error("dashes with the flag")
	}
}

func TestFrontShield(t *testing.T) {
	for _, from := range []struct {
		facing float64
		dies   bool
	}{{math.Pi, false}, {0, true}} { // B looks at A, or away
		w, a, b := flat(Standard, Heavy)
		b.A, b.Damage = from.facing, 1
		use(w, 2)
		if w.Locked(a) == !from.dies {
			t.Errorf("sights are wrong, facing %.1f", from.facing)
		}
		w.SetInput(1, Input{Fire: true})
		for range 40 {
			w.Step(.03)
		}
		if (b.Deaths > 0) != from.dies {
			t.Errorf("facing %.1f: destroyed %v", from.facing, b.Deaths > 0)
		}
	}
}

func TestSmokeHides(t *testing.T) {
	w, a, b := flat(Standard, Standard)
	if w.Hidden(a, b) || !w.Locked(a) {
		t.Fatal("hidden without smoke")
	}
	use(w, 1)
	for range 20 {
		w.Step(.03)
	}
	snap := w.Snapshot()
	if !w.Hidden(a, b) || !w.Hidden(b, a) || w.Locked(a) || !snap.Hidden(snap.Find(1), snap.Find(2)) {
		t.Error("seen through the smoke")
	}
	b.X, b.Z = a.X+60, a.Z
	if w.Hidden(a, b) {
		t.Error("smoke hides what is beside it")
	}
	for range 250 {
		w.Step(.03)
	}
	if len(w.Smoke) != 0 || len(snap.Smoke) != 1 {
		t.Error("smoke stays, or a snapshot changed")
	}
}

func TestStreaksAndMedals(t *testing.T) {
	w, a, b := flat(Standard, Standard)
	w.Rules.Win = 2 // doubled
	for i := range 4 {
		b.Dead, b.Shield, b.X, b.Z, a.reload = 0, 0, a.X, a.Z+60, 0
		w.SetInput(1, Input{Fire: true})
		for range 30 {
			w.Step(.03)
		}
		if a.Kills != i+1 {
			t.Fatal("missed")
		}
		if want := []string{"", "Double kill", "Triple kill", ""}[i]; i < 3 && a.Call.Text != want {
			t.Errorf("kill %d: %q", i+1, a.Call.Text)
		}
	}
	if w.Over <= 0 || len(w.Medals) != 2 || w.Medals[0].Title != "Best streak" || w.Medals[1].Title != "Longest shot" || a.Longest < 55 || a.Longest > 60 {
		t.Errorf("medals %+v", w.Medals)
	}
	w.newRound()
	if a.Streak != 0 || a.Longest != 0 || w.Medals != nil {
		t.Error("carried into the next round")
	}
	a.Streak = 3
	if w.destroy(a, source{"B", 2}); a.Streak != 0 {
		t.Error("streak goes on")
	}
}

func TestPing(t *testing.T) {
	w, a, _ := flat(Standard, Standard)
	w.Point(1)
	if len(w.Pings) != 1 || Dist(w.Pings[0].X, w.Pings[0].Z, a.X, a.Z) < 30 {
		t.Fatalf("%+v", w.Pings)
	}
	first := w.Pings[0]
	a.A++
	w.Point(1) // too soon
	if w.Pings[0] != first {
		t.Error("pinged twice at once")
	}
	w.Time += 2
	w.Point(1)
	if len(w.Pings) != 1 || w.Pings[0] == first {
		t.Errorf("%+v", w.Pings)
	}
}

// E ends the zoom, but holding it does not, even where that looks like pressing
// it again after half a second.
func TestZoomEndsEarly(t *testing.T) {
	w, a, _ := flat(Lancer, Standard)
	run := func(seconds float64, e bool) {
		for range int(seconds*30 + .5) {
			w.SetInput(1, Input{Ability: e})
			w.Step(1. / 30)
		}
	}
	run(.15, true)
	run(.35, false)
	run(1, true)
	if !a.Using(Zoomed) {
		t.Fatal("holding E ended the zoom")
	}
	run(.2, false)
	run(.1, true)
	if a.Using(Zoomed) || a.Cool <= 0 {
		t.Error("still zoomed, or ready again at once")
	}
}

// One computer tank alone on its side has to go for the flag.
func TestLoneCPUAttacks(t *testing.T) {
	w := NewWorld()
	w.Rules.Mode = "ctf"
	w.Join("ann")
	w.Join("bob")
	for team := 1; team <= 2; team++ {
		some := false
		for _, k := range w.Tanks {
			some = some || k.CPU && k.Team == team && w.attacks(k)
		}
		if !some {
			t.Error("nobody attacks for team", team)
		}
	}
}

func TestPromotion(t *testing.T) {
	w := NewWorld()
	rank := "Recruit"
	w.Standing = func(string) (string, int) { return rank, 0 }
	id, _, _ := w.JoinAs("ann", "key", Standard)
	a := w.Find(id)
	if a.Rank != "Recruit" {
		t.Error("no rank on joining")
	}
	w.OnResult = func(Result) { rank = "Private" }
	w.Feed = nil
	twin, _, _ := w.JoinAs("ann", "key", Standard)
	w.Feed = nil
	if w.record(a, true); a.Rank != "Private" || len(w.Feed) != 1 {
		t.Error("not promoted", a.Rank, w.Feed)
	}
	if w.record(w.Find(twin), false); w.Find(twin).Rank != "Private" || len(w.Feed) != 1 {
		t.Error("announced twice", w.Feed)
	}
}

// A key held since before a respawn must not fire or end the shield.
func TestHeldKeysWaitAfterRespawn(t *testing.T) {
	w, a, _ := flat(Standard, Standard)
	w.destroy(a, source{"B", 2})
	hold := func(n int) {
		for range n {
			w.SetInput(1, Input{Fire: true, Ability: true})
			w.Step(.03)
		}
	}
	for a.Dead > 0 {
		hold(1)
	}
	if hold(10); a.Shots != 0 || a.Shield <= 0 || a.Cool > 0 {
		t.Errorf("shots %d shield %.1f cooldown %.1f", a.Shots, a.Shield, a.Cool)
	}
	w.SetInput(1, Input{})
	if hold(1); a.Shots != 1 || a.Cool <= 0 {
		t.Error("a new press does nothing")
	}
}

func TestHoldingFireDoesNotSkipReplay(t *testing.T) {
	w, a, _ := flat(Standard, Standard)
	w.SetInput(1, Input{Fire: true})
	w.destroy(a, source{"B", 2})
	for i := range 100 { // three seconds
		if i%7 != 0 { // a slow session misses some steps
			w.SetInput(1, Input{Fire: true})
		}
		w.Step(.03)
	}
	w.Step(.03)
	if a.Dead <= 0 {
		t.Error("skipped")
	}
}

func TestDashEndsAtTheFlag(t *testing.T) {
	w, a, _ := flat(Scout, Standard)
	w.Rules.Mode, w.Rules.Win = "ctf", 3
	use(w, 1)
	a.X, a.Z = w.Flags[1].X, w.Flags[1].Z
	w.Step(.03)
	x, z := a.X, a.Z
	w.SetInput(1, Input{Drive: 1})
	w.Step(.1)
	if d := Dist(x, z, a.X, a.Z); !w.Carries(a) || d > 2 {
		t.Errorf("carries %v, moved %.1f", w.Carries(a), d)
	}
}

func TestStreakIsForOneLife(t *testing.T) {
	w, a, _ := flat(Standard, Standard)
	w.destroy(a, source{"B", 2})
	if w.scoreKill(a, 50); a.Kills != 1 || a.Streak != 0 {
		t.Errorf("kills %d streak %d", a.Kills, a.Streak)
	}
}

// Computer tanks of every class use their abilities, at the default skill.
func TestCPUsUseAbilities(t *testing.T) {
	used := map[Class]int{}
	w := NewWorld()
	w.Rules = Rules{Mode: "coop", CPU: "adaptive", Arena: "Ring"}
	for range 5 {
		w.Join("p")
	}
	was := map[int]float64{}
	for range 30 * 240 {
		w.Step(1. / 30)
		for _, k := range w.Tanks {
			if k.CPU && k.Cool > was[k.ID] {
				used[k.Class]++
			}
			was[k.ID] = k.Cool
		}
	}
	for _, c := range Classes {
		if used[c] == 0 {
			t.Errorf("%s never does: %v", c, used)
		}
	}
}

func TestShieldSaysBlocked(t *testing.T) {
	w, _, b := flat(Standard, Heavy)
	b.A = math.Pi
	use(w, 2)
	w.SetInput(1, Input{Fire: true})
	for range 40 {
		w.Step(.03)
	}
	if b.Call.Text != "Blocked" {
		t.Errorf("%q", b.Call.Text)
	}
}

func TestChangeTank(t *testing.T) {
	w, a, _ := flat(Standard, Standard)
	w.Choose(1, Heavy)
	if w.Step(.03); a.Class != Standard {
		t.Error("changed in the middle of a life")
	}
	w.destroy(a, source{name: "a missile"})
	for a.Dead > 0 {
		w.Step(.03)
	}
	if a.Class != Heavy || a.Changing {
		t.Error("still a", a.Class)
	}
	w.scoreKill(a, 10)
	if w.Choose(1, Scout); a.KillsBy[Heavy] != 1 {
		t.Error("kills by class", a.KillsBy)
	}
	if w.newRound(); a.Class != Scout || a.KillsBy != [4]int{} {
		t.Error("not changed for the new round")
	}
}

func TestReloadBar(t *testing.T) {
	w, a, _ := flat(Heavy, Standard)
	a.A = math.Pi / 2 // at nothing
	if a.Ready() != 1 {
		t.Error("not ready at the start")
	}
	w.SetInput(1, Input{Fire: true})
	last := -1.0
	for w.Step(.03); a.Ready() < 1; w.Step(.03) {
		if r := a.Ready(); r < last {
			t.Fatal("goes back")
		} else {
			last = r
		}
	}
	w.SetInput(1, Input{Fire: true})
	if w.Step(.03); a.Shots != 2 {
		t.Error("full, but does not fire")
	}
}

func TestResultsScreenIsAlive(t *testing.T) {
	w, _, _ := flat(Standard, Standard)
	w.Over, w.Bursts = ResultsTime, []Burst{{}}
	w.notify("news")
	for range 70 {
		w.Step(.1)
	}
	if len(w.Bursts) != 0 || len(w.Feed) != 0 || w.Over <= 0 {
		t.Error("frozen", w.Bursts, w.Feed, w.Over)
	}
}

// Beneath the hill, or a base on a bridge, does not count.
func TestObjectivesHaveAHeight(t *testing.T) {
	w, a, _ := duel("hill")
	w.Land = &Land{Levels: []Level{{W: 20, D: 20, Low: 4.4, Top: 5}}}
	a.X, a.Z = 0, 0
	if w.stepHill(.1); w.Holder != 0 {
		t.Error("held from below")
	}
	a.Y = 5
	if w.stepHill(.1); w.Holder != 1 {
		t.Error("not held from the top")
	}
	w, a, _ = duel("ctf")
	x, z := Base(1)
	w.Land = &Land{Levels: []Level{{X: x, Z: z, W: 20, D: 20, Low: 4.4, Top: 5}}}
	a.X, a.Z, w.Flags[1].Carrier = x, z, a.ID
	if w.stepFlags(.1); w.Captures[1] != 0 {
		t.Error("captured beneath the base")
	}
	a.Y = 5
	if w.stepFlags(.1); w.Captures[1] != 1 {
		t.Error("not captured in the base")
	}
}

func TestReplaySurvivesSlowTicks(t *testing.T) {
	w := NewWorld()
	w.Join("ann")
	for range 60 {
		w.Step(.1) // maximum clamped step under load
		if w.Time >= ReplayDelay && w.Snapshot().Past == nil {
			t.Fatalf("no Past at %.2fs", w.Time)
		}
	}
}

func TestHeavyDoesNotShieldFromBehind(t *testing.T) {
	w, foe, heavy := flat(Standard, Heavy)
	w.Rules.CPU = "hard"
	heavy.CPU = true
	heavy.A = 0 // facing +Z, away from foe at Z=0 (heavy is at Z=40)
	foe.A = 0   // aiming straight at heavy's rear
	for range 200 {
		w.tactics(heavy)
		if heavy.in.Ability {
			t.Fatal("raised front shield against a shot from behind")
		}
	}
}

func TestSmokeLosesMissile(t *testing.T) {
	w, me, _ := flat(Standard, Standard)
	me.Shield = 0
	w.events, w.saucerIn, w.missileIn = true, 999, 999
	w.Missile = Missile{X: me.X, Z: me.Z + 55, A: math.Pi, Left: 10, Target: me.ID, Live: true}
	use(w, me.ID) // drop smoke ahead (+Z, between me and the missile)
	for range 20 {
		w.Step(.03)
	}
	if !w.Missile.Lost || me.Call.Text != "Lost the missile" {
		t.Fatalf("lost %v, call %q", w.Missile.Lost, me.Call.Text)
	}
	me.X += 15 // step aside while it flies blind
	for range 120 {
		w.Step(.03)
	}
	if me.Deaths != 0 {
		t.Error("a lost missile still tracked the player")
	}
}

func TestHoppingMissileCanBeAimedAt(t *testing.T) {
	w, me, _ := flat(Standard, Standard)
	w.Missile = Missile{X: me.X, Z: me.Z + 25, Y: 7, Live: true, Target: me.ID}
	if rise := w.elevation(me); rise < .15 {
		t.Errorf("gun stayed flat (%.2f) while missile hopped", rise)
	}
	if !w.Locked(me) {
		t.Error("cannot lock onto a hopping missile")
	}
}

func TestShieldParryReadiesGun(t *testing.T) {
	w, foe, heavy := flat(Standard, Heavy)
	heavy.A, heavy.reload = math.Pi, 1.1
	use(w, heavy.ID)
	w.SetInput(foe.ID, Input{Fire: true})
	for range 30 {
		w.Step(.03)
	}
	if heavy.Call.Text != "Blocked" || heavy.reload > .2 {
		t.Errorf("call %q, reload %.2f", heavy.Call.Text, heavy.reload)
	}
}

func TestShellClash(t *testing.T) {
	w, a, b := flat(Standard, Standard)
	b.A = math.Pi
	w.SetInput(a.ID, Input{Fire: true})
	w.SetInput(b.ID, Input{Fire: true})
	for range 30 {
		w.Step(.03)
	}
	if a.Shot.Live || b.Shot.Live || a.Deaths != 0 || b.Deaths != 0 || a.Call.Text != "Shell clash" {
		t.Errorf("live %v/%v deaths %d/%d call %q", a.Shot.Live, b.Shot.Live, a.Deaths, b.Deaths, a.Call.Text)
	}
}

func TestSaucerBonusAndArmourRepair(t *testing.T) {
	w, me, _ := flat(Heavy, Standard)
	me.Damage, me.Cool = 1, 9
	w.Saucer = Saucer{X: me.X, Z: me.Z + 20, Live: true, Left: 9}
	w.SetInput(me.ID, Input{Fire: true})
	for range 15 {
		w.Step(.03)
	}
	if me.Damage != 0 || me.Cool != 0 || me.Boost[Rapid] <= 0 || me.Boost[Radar] <= 0 {
		t.Errorf("saucer bonus missing: dmg %d cool %.1f boost %v", me.Damage, me.Cool, me.Boost)
	}
	me.Damage = 1
	w.Pickups = []Pickup{{Kind: Armour, X: me.X, Z: me.Z, Left: 9}}
	w.stepPickups(.03)
	if me.Damage != 0 {
		t.Error("armour pickup did not repair a Heavy")
	}
}

func TestBountyAndAirborne(t *testing.T) {
	w, a, b := flat(Scout, Standard)
	a.Shot.Air = true
	w.scoreKill(a, 30)
	if a.Points != 1000+airPoints || a.Call.Text != "Airborne +500" {
		t.Errorf("airborne: points %d call %q", a.Points, a.Call.Text)
	}
	b.Streak, a.Cool, a.Points = BountyStreak, 6, 0
	w.destroy(b, source{a.Name, a.ID})
	if a.Points != bountyPoints || a.Cool != 0 || a.Call.Text != "Bounty +1500" {
		t.Errorf("bounty: points %d cool %.1f call %q", a.Points, a.Cool, a.Call.Text)
	}
}

// The shell remembers whether its tank was in the air, however far it flies.
func TestAirborneIsAboutFiring(t *testing.T) {
	for _, d := range []float64{15, 40, 90} {
		for _, high := range []bool{true, false} {
			w, a, b := flat(Standard, Standard)
			a.A, a.Y, b.X, b.Z, b.Y, b.Shield = 0, 0, a.X, Wrap(a.Z+d), 0, 0
			if high {
				a.Y, a.fall = 5, 3
			}
			w.SetInput(1, Input{Fire: true})
			for i := 0; i < 90 && b.Deaths == 0; i++ {
				w.Step(1. / 30)
			}
			if got := a.Call.Text == "Airborne +500"; b.Deaths == 0 || got != high {
				t.Errorf("at %.0f, in the air %v: %d destroyed, called out %q", d, high, b.Deaths, a.Call.Text)
			}
		}
	}
}

func TestBountyIsNotHidden(t *testing.T) {
	w, a, b := flat(Standard, Standard)
	a.Streak, a.chain, a.lastKill, a.Shot.Air, b.Streak = 1, 1, w.Time, true, BountyStreak
	w.destroy(b, source{a.Name, a.ID})
	if w.scoreKill(a, 10); a.Call.Text != "Bounty +1500, Airborne +500, Double kill" {
		t.Error(a.Call.Text)
	}
	w.Step(.03)
	if w.scoreKill(a, 10); a.Call.Text != "Airborne +500, Triple kill" {
		t.Error("the next kill says", a.Call.Text)
	}
}

func TestComesBackLoaded(t *testing.T) {
	w, a, _ := flat(Lancer, Standard)
	a.reload = 1.5
	w.destroy(a, source{name: "a missile"})
	w.Choose(1, Scout)
	for a.Dead > 0 {
		w.Step(.03)
	}
	if a.Ready() != 1 {
		t.Error("came back still reloading")
	}
	a.reload = 1.5
	if w.newRound(); a.Ready() != 1 {
		t.Error("began a round still reloading")
	}
}

// Aiming at the scope's mark hits a crossing target that is higher or lower.
func TestLeadMarkHits(t *testing.T) {
	for _, high := range []float64{-5, 0, 3, 5} {
		for _, class := range []Class{Heavy, Standard, Scout} {
			w, a, b := flat(Lancer, class)
			a.X, a.Z, a.Y, a.Active = 0, 0, 5, 1
			b.X, b.Z, b.Y, b.A, b.used = 0, 80, 5+high, math.Pi/2, Input{Drive: 1}
			x, _, z := w.Lead(a, b)
			a.A = math.Atan2(x, z)
			shot := w.aimed(a)
			b.X, b.Z = x, z
			if _, h := w.trace(a, shot, 120); h.Tank != b {
				t.Errorf("missed a %s %.0f higher", class, high)
			}
		}
	}
}

func TestTeamsAreEvened(t *testing.T) {
	for _, mode := range []string{"teams", "ctf", "hill", "coop", "ffa"} {
		w := NewWorld()
		w.Rules = Rules{Mode: mode, CPU: "normal", Win: 3}
		var ids []int
		for i := range 8 {
			id, _, _ := w.Join("p" + itoa(i))
			ids = append(ids, id)
		}
		sides := map[int]int{}
		for _, id := range ids {
			sides[id] = w.Find(id).Team
		}
		if mode == "coop" || mode == "ffa" {
			w.newRound()
			for _, id := range ids {
				if w.Find(id).Team != sides[id] {
					t.Error(mode, "moved someone")
				}
			}
			continue
		}
		for i := 1; i < 8; i += 2 { // all of team 2 leave
			w.Leave(ids[i])
		}
		if w.count(1, false) != 4 {
			t.Fatal(mode, "moved people in the middle of a round")
		}
		w.newRound()
		if w.count(1, false) != 2 || w.count(2, false) != 2 || len(w.Tanks) != 4 {
			t.Errorf("%s: %d and %d people, %d tanks", mode, w.count(1, false), w.count(2, false), len(w.Tanks))
		}
		if w.Find(ids[0]).Team != 1 || w.Find(ids[2]).Team != 1 || w.Find(ids[6]).Call.Text != "You are now on Team 2" {
			t.Error(mode, "moved the wrong people")
		}
		if w.TeamKills(1) != 0 || w.TeamKills(2) != 0 {
			t.Error(mode, "kills were carried over")
		}
		w.Leave(ids[0]) // 1 and 2: near enough
		if w.newRound(); w.count(1, false) != 1 || w.count(2, false) != 2 {
			t.Error(mode, "moved someone for a gap of one")
		}
	}
}

func TestSkillChangesInARound(t *testing.T) {
	w := NewWorld()
	id, _, _ := w.Join("ann")
	w.Find(id).Points, w.Find(id).Kills = 3000, 3
	round := w.Round
	if err := w.SetCPU("hard"); err != nil || w.Rules.CPU != "hard" || w.skill() != .95 {
		t.Error("not hard", err)
	}
	if err := w.SetCPU("genius"); err == nil || w.Rules.CPU != "hard" {
		t.Error("took a wrong skill")
	}
	if w.Round != round || w.Find(id).Points != 3000 || w.Find(id).Kills != 3 {
		t.Error("the round was lost")
	}
}
