// Package game holds the rules and the simulation: tanks, shells, rounds and computer
// players. It knows nothing of screens or networks.
package game

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	arena     = 300.0 // the field wraps around at this size
	BurstLife = 1.6
	SparkLife = .45
	feedLife  = 6.0
	respawnIn = 3.0
	// People destroyed by a tank see a replay first, then what happened this
	// long ago, until they come back.
	ReplayAfter = 1.2
	ReplayDelay = 3.4
	replayEnds  = 4.5
	shieldTime  = 2.5
	minTanks    = 3 // computer tanks make up the numbers to this
	MaxPlayers  = 8
	// Beyond radar (115) and gun (120) range: about nine seconds' drive.
	cpuDistance = 125.0

	ShellHeight = 1.75
)

func itoa(n int) string { return strconv.Itoa(n) }

// Wrap gives the shortest signed distance on the wrapping field.
func Wrap(d float64) float64 { return d - arena*math.Round(d/arena) }

// Dist is the distance between two points on the wrapping field.
func Dist(ax, az, bx, bz float64) float64 { return math.Hypot(Wrap(ax-bx), Wrap(az-bz)) }

// Shape is the kind of an obstacle.
type Shape int

const (
	Cube Shape = iota
	Low
	Pyramid
	Silo
	Dome
	Tower
	Rock
	Crate
)

// Obstacle is scenery that stops tanks and shells.
type Obstacle struct {
	Shape   Shape
	X, Z, A float64
	Y       float64 // what it stands on
}

type Input struct {
	Drive, Turn int
	Fire        bool
	Ability     bool
	Slow        bool // turn slowly
}

type Shot struct {
	X, Z, A, Gone float64
	Y, Rise       float64 // height, and climb for each unit of distance
	Live          bool
	Air           bool // fired by a tank in mid-air
}

type Tank struct {
	ID       int
	Name     string
	CPU      bool
	Class    Class
	Next     Class // to come back in, if Changing
	Changing bool
	KillsBy  [len(specs)]int // with each class, this round
	Damage   int             // hits taken since it came back
	X, Z, A  float64
	Y        float64 // height
	Rise     float64 // of the gun
	Team     int     // 0 when everyone is an enemy
	Dead     float64 // seconds until it comes back
	Shield   float64 // seconds of safety left after coming back
	Points   int
	KilledBy string
	Killer   int     // tank ID, or 0
	Down     float64 // seconds since it was destroyed
	Kills    int
	Deaths   int
	Shots    int
	Hits     int
	Captures int
	Boost    [3]float64 // seconds left, by Kind
	Blocked  bool
	Shot     Shot // one shell in the air at a time, as in the arcade

	Active, Cool float64 // seconds left of the ability, and until the next
	Mark         float64 // seconds left of the hit marker
	MarkKill     bool
	Call         Notice // praise and the like, for this player alone
	Streak       int    // kills since it was last destroyed
	BestStreak   int    // this round
	Longest      float64
	Rank         string // of the player's record, or empty

	in     Input
	keys   Input // held down now, as last heard
	wait   Input // keys held since before it came back, which do not count yet
	fresh  bool  // fire was pressed since the last step
	again  bool  // and the ability
	yaw    float64
	fall   float64 // speed
	reload float64
	brain  brain
	used   Input  // what the last step acted on
	delays int    // times a respawn was put off
	key    string // who this is across visits, or empty
	saved  bool   // this round is in the records

	chain            int // kills in quick succession
	lastKill, pinged float64
	dailies          int // challenges done, when last looked up
}

type Burst struct {
	X, Y, Z, Age float64
	Spark        bool // a shell hitting an obstacle, not a tank blowing up
}

type Notice struct {
	Text string
	Age  float64
	Team int // that may see it; 0 is everyone
}

// World is the whole game. The exported methods that players' sessions use
// (Join, Leave, SetInput, Step, Snapshot) lock it; the rest expect the lock.
type World struct {
	mu        sync.Mutex
	Time      float64
	Land      *Land // nil when flat
	Obstacles []Obstacle
	Tanks     []*Tank
	Bursts    []Burst
	Feed      []Notice
	Saucer    Saucer
	Missile   Missile
	Rules     Rules
	Round     int
	Over      float64 // seconds left of the results screen
	Winner    string
	Arena     string
	Pickups   []Pickup
	Flags     [2]Flag    // by team, less one
	Captures  [3]int     // by team
	Held      [3]float64 // seconds on the hill, by team
	Holder    int        // team on the hill, 0 or Contested
	Banner    Notice     // an announcement across the screen
	Smoke     []Cloud
	Pings     []Ping
	Medals    []Medal // of the round that just ended
	Past      *World  // the moment to show in replays; only in a Snapshot

	nextID              int
	gone                [3]int // kills by tanks that left, per team
	closing             bool   // match point has been announced
	events              bool
	saucerIn, missileIn float64
	pickupIn            float64
	arena               int
	tape                []*World
	OnResult            func(Result)

	// Standing looks up the rank under a key, and how many daily challenges
	// were done.
	Standing func(key string) (rank string, dailies int)
}

// Prepare maps every arena for the computer tanks, so that no round has to
// wait for it.
func Prepare() {
	var all sync.WaitGroup
	for _, l := range lands {
		all.Add(1)
		go func() { defer all.Done(); l.find() }()
	}
	all.Wait()
}

func NewWorld() *World {
	w := &World{Rules: Rules{Mode: "ffa", CPU: "adaptive", Win: 10}, events: true, saucerIn: 30, missileIn: 50, pickupIn: 8}
	w.setArena(0)
	w.resetObjectives()
	return w
}

func (w *World) setArena(i int) {
	w.arena = i
	w.Arena, w.Land = Arenas[i].Name, lands[i]
	w.Obstacles = w.Land.obstacles
}

// CleanName keeps names drawable and safe to print in other terminals.
func CleanName(s string) string {
	var b []byte
	for i := 0; i < len(s) && len(b) < 12; i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' {
			b = append(b, c)
		}
	}
	if len(b) == 0 || strings.HasPrefix(string(b), "CPU") { // nobody may pose as a computer tank
		return "PLAYER"
	}
	return string(b)
}

func (w *World) uniqueName(base string) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(w.Tanks, func(t *Tank) bool { return t.Name == n })
	}
	name := base
	for i := 2; taken(name); i++ {
		name = base + "-" + itoa(i)
	}
	return name
}

func (w *World) add(name string, cpu bool, team int) *Tank {
	w.nextID++
	t := &Tank{ID: w.nextID, Name: name, CPU: cpu, Team: team}
	if cpu {
		t.Class = w.cpuClass()
	}
	w.spawn(t)
	w.Tanks = append(w.Tanks, t)
	return t
}

func (w *World) notify(format string, args ...any) {
	w.tell(Notice{Text: fmt.Sprintf(format, args...)})
}

// tell adds to the feed, which keeps a few lines for each side.
func (w *World) tell(n Notice) {
	const most = 4
	same := 0
	for _, o := range w.Feed {
		if o.Team == n.Team {
			same++
		}
	}
	if same >= most {
		i := slices.IndexFunc(w.Feed, func(o Notice) bool { return o.Team == n.Team })
		w.Feed = slices.Delete(w.Feed, i, i+1)
	}
	w.Feed = append(w.Feed, n)
}

// Players counts the people in the game. Outside this package, call it on a
// Snapshot.
func (w *World) Players() (n int) {
	for _, t := range w.Tanks {
		if !t.CPU {
			n++
		}
	}
	return n
}

// Online is Players for use outside this package, without a Snapshot.
func (w *World) Online() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Players()
}

// balance adds or removes computer tanks so each side has as many as it should.
func (w *World) balance() {
	teams := []int{0}
	if w.Rules.HasTeams() {
		teams = []int{1, 2}
	}
	for _, team := range teams {
		want, have := w.wantCPUs(team), w.count(team, true)
		for ; have < want; have++ {
			for i := 1; ; i++ {
				if n := "CPU-" + itoa(i); w.uniqueName(n) == n {
					w.add(n, true, team)
					break
				}
			}
		}
		for i := len(w.Tanks) - 1; i >= 0 && have > want; i-- {
			if t := w.Tanks[i]; t.CPU && t.Team == team {
				w.dropFlag(t)
				w.gone[team] += t.Kills
				w.Tanks = slices.Delete(w.Tanks, i, i+1)
				have--
			}
		}
	}
}

// Join adds a player and returns the tank's id and final name.
func (w *World) Join(name string) (id int, final string, ok bool) {
	return w.JoinAs(name, "", Standard)
}

// JoinAs is Join with a choice of tank, for someone whose results count towards
// the record of their key.
func (w *World) JoinAs(name, key string, class Class) (id int, final string, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Players() >= MaxPlayers {
		return 0, "", false
	}
	if w.Players() == 0 {
		w.newRound()
	}
	t := w.add(w.uniqueName(CleanName(name)), false, w.teamFor())
	t.key, t.Class = key, class
	if w.Standing != nil && key != "" {
		t.Rank, t.dailies = w.Standing(key)
	}
	w.balance()
	w.notify("%s joined", t.Name)
	return t.ID, t.Name, true
}

// Choose picks the tank in which a player comes back next time.
func (w *World) Choose(id int, class Class) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.Find(id); t != nil {
		t.Next, t.Changing = class, class != t.Class
	}
}

// Ready is how far a tank is with reloading, from 0 to 1. The next shell also has
// to wait until the last one lands.
func (t *Tank) Ready() float64 {
	spec := t.Class.Spec()
	ready := 1 - math.Max(0, t.reload)/spec.Reload
	if t.Shot.Live {
		ready = math.Min(ready, t.Shot.Gone/spec.Range)
	}
	return math.Max(0, math.Min(1, ready))
}

// FlashTime is how long the flash of a gun can be seen.
const FlashTime = .13

// Fired is how many seconds ago a tank fired, if that was less than FlashTime.
func (t *Tank) Fired() (ago float64, ok bool) {
	ago = t.Class.Spec().Reload - t.reload
	return ago, t.Dead <= 0 && ago >= 0 && ago < FlashTime
}

// RecordScores saves the points of everyone still playing.
func (w *World) RecordScores() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range w.Tanks {
		w.record(t, false)
	}
}

// Leave removes a player and returns their final tally.
func (w *World) Leave(id int) (kills, deaths, points int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.Find(id); t != nil {
		kills, deaths, points = t.Kills, t.Deaths, t.Points
		w.record(t, false)
		w.dropFlag(t)
		w.gone[t.Team] += t.Kills
		w.Tanks = slices.DeleteFunc(w.Tanks, func(o *Tank) bool { return o == t })
		w.notify("%s left", t.Name)
		w.balance()
	}
	return
}

// Find returns the tank with this id, or nil. Outside this package, call it on
// a Snapshot.
func (w *World) Find(id int) *Tank {
	for _, t := range w.Tanks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (w *World) SetInput(id int, in Input) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.Find(id); t != nil {
		t.fresh = t.fresh || in.Fire && !t.keys.Fire
		t.again = t.again || in.Ability && !t.keys.Ability
		t.keys = in
		t.wait.Fire, t.wait.Ability = t.wait.Fire && in.Fire, t.wait.Ability && in.Ability
		in.Fire, in.Ability = in.Fire && !t.wait.Fire, in.Ability && !t.wait.Ability
		// A tap lasts until a step has used it; letting go of a key that was
		// already in use counts at once.
		in.Fire, in.Ability = in.Fire || t.in.Fire, in.Ability || t.in.Ability
		if in.Turn == 0 && t.used.Turn == 0 {
			in.Turn, in.Slow = t.in.Turn, t.in.Slow
		}
		if in.Drive == 0 && t.used.Drive == 0 {
			in.Drive = t.in.Drive
		}
		t.in = in
	}
}

// Snapshot copies everything drawing needs, so sessions render unlocked.
func (w *World) Snapshot() *World {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.copy()
	if len(w.tape) > 0 && w.Time-w.tape[0].Time >= ReplayDelay-.1 {
		c.Past = w.tape[0]
	}
	return c
}

func (w *World) copy() *World {
	c := &World{Time: w.Time, Land: w.Land, Obstacles: w.Obstacles, Bursts: slices.Clone(w.Bursts), Feed: slices.Clone(w.Feed),
		Saucer: w.Saucer, Missile: w.Missile, Rules: w.Rules, Round: w.Round, Over: w.Over, Winner: w.Winner, gone: w.gone,
		Arena: w.Arena, Pickups: w.Pickups, Flags: w.Flags, Captures: w.Captures, Held: w.Held, Holder: w.Holder, Banner: w.Banner,
		Smoke: slices.Clone(w.Smoke), Pings: slices.Clone(w.Pings), Medals: w.Medals}
	tanks := make([]Tank, len(w.Tanks)) // together, to allocate only once
	c.Tanks = make([]*Tank, len(w.Tanks))
	for i, t := range w.Tanks {
		tanks[i] = *t
		c.Tanks[i] = &tanks[i]
	}
	return c
}

// film keeps the last few seconds, for replays. Its frames never change.
func (w *World) film() {
	if w.Players() == 0 {
		w.tape = nil
		return
	}
	old := 0
	for old+1 < len(w.tape) && w.Time-w.tape[old+1].Time >= ReplayDelay {
		old++
	}
	w.tape = slices.Delete(w.tape, 0, old) // which also lets go of them
	feed, pings := w.Feed, w.Pings
	w.Feed, w.Pings = nil, nil // replays do not show these
	w.tape = append(w.tape, w.copy())
	w.Feed, w.Pings = feed, pings
}

func (w *World) blocked(t *Tank, nx, nz float64) bool {
	hit := func(ox, oz, r float64) bool {
		d := Dist(ox, oz, nx, nz)
		return d < r && d < Dist(ox, oz, t.X, t.Z) // backing out is always allowed
	}
	if deep := w.Land.wall(nx, nz, t.Y); deep > 0 && deep > w.Land.wall(t.X, t.Z, t.Y) {
		return true
	}
	for _, o := range w.Obstacles {
		if o.level(t.Y) && hit(o.X, o.Z, o.Shape.size().block) {
			return true
		}
	}
	for _, o := range w.Tanks {
		if o != t && o.Dead <= 0 && math.Abs(o.Y-t.Y) < clearance && hit(o.X, o.Z, 5.5) {
			return true
		}
	}
	return false
}

func (w *World) Step(dt float64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Time += dt
	if w.Banner.Age -= dt; w.Banner.Age <= 0 {
		w.Banner = Notice{}
	}
	if w.Over > 0 {
		w.age(dt) // behind the results things go on fading
		if w.Over -= dt; w.Over <= 0 {
			w.newRound()
		}
		return
	}
	for _, t := range w.Tanks {
		t.Mark = math.Max(0, t.Mark-dt)
		if t.Call.Age -= dt; t.Call.Age <= 0 {
			t.Call = Notice{}
		}
		if t.Dead > 0 {
			t.Blocked = false
			t.Down += dt
			if t.fresh && t.Down > ReplayAfter { // skip the replay
				t.Dead, t.Killer = math.Min(t.Dead, respawnIn-t.Down), 0
			}
			if t.Dead -= dt; t.Dead <= 0 {
				// A computer tank with nowhere distant to go waits a little.
				if good := w.spawn(t); !good && t.CPU && t.delays < 10 {
					t.Dead = 1
					t.delays++
				} else {
					t.delays = 0
				}
			}
		} else {
			if t.CPU {
				w.think(t, dt)
				w.tactics(t)
			}
			w.stepAbility(t, dt)
			t.Shield = math.Max(0, t.Shield-dt)
			for i := range t.Boost {
				t.Boost[i] = math.Max(0, t.Boost[i]-dt)
			}
			w.move(t, dt)
		}
		t.used, t.in.Fire, t.in.Ability, t.fresh, t.again = t.in, false, false, false, false
		if w.Over > 0 { // that was the winning shot
			return
		}
	}
	w.clashes(dt)
	for _, t := range w.Tanks {
		if t.Shot.Live {
			w.moveShot(t, t.ShellSpeed()*dt)
		}
		if w.Over > 0 {
			return
		}
	}
	if w.events && w.Players() > 0 {
		w.stepEvents(dt)
		w.stepPickups(dt)
	}
	if w.stepObjectives(dt); w.Over > 0 {
		return
	}
	w.age(dt)
	w.film()
}

// age fades explosions, smoke, pings and news.
func (w *World) age(dt float64) {
	for i := range w.Bursts {
		w.Bursts[i].Age += dt
	}
	w.Bursts = slices.DeleteFunc(w.Bursts, func(b Burst) bool { return b.Age >= BurstLife || b.Spark && b.Age >= SparkLife })
	for i := range w.Smoke {
		w.Smoke[i].Age += dt
	}
	w.Smoke = slices.DeleteFunc(w.Smoke, func(c Cloud) bool { return c.Age >= SmokeLife })
	for i := range w.Pings {
		w.Pings[i].Age += dt
	}
	w.Pings = slices.DeleteFunc(w.Pings, func(p Ping) bool { return p.Age >= PingLife })
	for i := range w.Feed {
		w.Feed[i].Age += dt
	}
	w.Feed = slices.DeleteFunc(w.Feed, func(n Notice) bool { return n.Age >= feedLife })
}

// slowTurn is the share of the turning speed while a key may still be held.
const slowTurn = .2

func (w *World) move(t *Tank, dt float64) {
	// Turning eases in, so a tap gives a fine adjustment. For people it is brief,
	// because it adds to the delay of their connection.
	spec := t.Class.Spec()
	ease := spec.Turn * 20 * dt
	if t.CPU {
		ease /= 6
	}
	if t.in.Turn == 0 {
		t.yaw = 0
	} else {
		want := float64(t.in.Turn) * spec.Turn
		if t.Using(Zoomed) {
			want *= zoomTurn
		}
		if t.in.Slow {
			want *= slowTurn
		}
		t.yaw += math.Max(-ease, math.Min(ease, want-t.yaw))
	}
	t.A = math.Remainder(t.A+t.yaw*dt, 2*math.Pi)
	speed := t.speed()
	if w.Carries(t) {
		speed *= .8 // so that it can be caught
	}
	if t.Using(Dash) && !w.Carries(t) {
		if speed == 0 {
			speed = spec.Speed
		}
		speed *= dashSpeed
	}
	s, c := math.Sincos(t.A)
	// A fast tank moves in short steps, or it would miss walls and ramps.
	n := math.Max(1, math.Ceil(math.Abs(speed)*dt))
	for range int(n) {
		nx, nz := t.X+s*speed*dt/n, t.Z+c*speed*dt/n
		t.Blocked = speed != 0 && w.blocked(t, nx, nz)
		if !t.Blocked {
			t.X, t.Z = Wrap(nx), Wrap(nz)
		}
		w.settle(t, dt/n)
	}
	// The sight glides to where the gun points, faster through a scope.
	glide := 1.5 * dt
	if t.Using(Zoomed) {
		glide *= 2
	}
	t.Rise += math.Max(-glide, math.Min(glide, w.elevation(t)-t.Rise))
	t.reload -= dt
	if t.in.Fire && !t.Shot.Live && t.reload <= 0 {
		t.reload, t.Shield = spec.Reload, 0 // no shooting from safety
		t.Shots++
		// Start at the tank's centre so the gun cannot poke through a corner.
		t.Shot = w.aimed(t)
		t.Shot.Air = t.fall > 2
		w.moveShot(t, spec.muzzle)
	}
}

func (t *Tank) speed() float64 {
	switch {
	case t.in.Drive > 0:
		return t.Class.Spec().Speed
	case t.in.Drive < 0:
		return -t.Class.Spec().Reverse
	}
	return 0
}

// ShellSpeed is how fast a shell from this tank flies.
func (t *Tank) ShellSpeed() float64 {
	speed := t.Class.Spec().Shell
	if t.Boost[Rapid] > 0 {
		speed *= rapidSpeed
	}
	return speed
}

// Velocity is how fast and which way a tank is moving across the ground.
func (w *World) Velocity(t *Tank) (vx, vz float64) {
	if t.Dead > 0 || t.Blocked {
		return 0, 0
	}
	var sp float64
	switch {
	case t.used.Drive > 0:
		sp = t.Class.Spec().Speed
	case t.used.Drive < 0:
		sp = -t.Class.Spec().Reverse
	}
	if w.Carries(t) {
		sp *= .8
	}
	if t.Using(Dash) && !w.Carries(t) {
		if sp == 0 {
			sp = t.Class.Spec().Speed
		}
		sp *= dashSpeed
	}
	s, c := math.Sincos(t.A)
	return s * sp, c * sp
}

// Lead is where a shell from t would meet another tank that keeps going, and
// the height that tank will stand at.
func (w *World) Lead(t, o *Tank) (x, y, z float64) {
	vx, vz := w.Velocity(o)
	dx, dz := Wrap(o.X-t.X), Wrap(o.Z-t.Z)
	// Solve |d + v*time| = muzzle + speed*time: shells start at the gun's tip.
	speed, muzzle := t.ShellSpeed(), t.Class.Spec().muzzle
	a := speed*speed - vx*vx - vz*vz // shells are faster than any tank
	b := dx*vx + dz*vz - muzzle*speed
	c := math.Max(0, dx*dx+dz*dz-muzzle*muzzle)
	flight := (b + math.Sqrt(b*b+a*c)) / a
	x, y, z = o.X+vx*flight, o.Y, o.Z+vz*flight
	if w.Land != nil {
		y, _, _ = w.Land.drive(o.X, o.Z, o.Y, x, z) // up ramps and over hills
	}
	return Wrap(x), y, Wrap(z)
}

// blockShot rewards a front-shield parry with a nearly ready gun.
func (t *Tank) blockShot() {
	t.reload = math.Min(t.reload, .2)
	t.call("Blocked")
}

// spawn picks a starting place. Computer tanks and people start well apart,
// out of range of each other; people start within reach of one another.
//
// It reports whether every wanted distance was met.
func (w *World) spawn(t *Tank) (good bool) {
	t.Down, t.Damage, t.Boost = 0, 0, [3]float64{}
	t.Active, t.Cool, t.wait, t.reload = 0, 0, t.keys, 0
	if t.Changing {
		t.Class, t.Changing = t.Next, false
	}
	t.Dead, t.Shield, t.yaw, t.in, t.brain = 0, shieldTime, 0, Input{}, brain{}
	var others, people []*Tank
	for _, o := range w.Tanks {
		if o != t && o.Dead <= 0 {
			others = append(others, o)
			if !o.CPU {
				people = append(people, o)
			}
		}
	}
	best, bx, bz := math.Inf(-1), 0.0, 0.0
	for range 400 {
		x, z := (rand.Float64()-.5)*arena, (rand.Float64()-.5)*arena
		around := func(cx, cz, lo, hi float64) {
			s, c := math.Sincos(rand.Float64() * 2 * math.Pi)
			d := between(lo, hi)
			x, z = Wrap(cx+s*d), Wrap(cz+c*d)
		}
		if w.Rules.Mode == "ctf" {
			bx, bz := Base(t.Team)
			around(bx, bz, 15, 45)
		} else if w.Rules.Mode == "hill" {
			around(0, 0, 60, 120)
		} else if !t.CPU && len(people) > 0 {
			o := people[rand.IntN(len(people))]
			around(o.X, o.Z, 45, 95)
		}
		if slices.ContainsFunc(w.Obstacles, func(o Obstacle) bool { return Dist(o.X, o.Z, x, z) < 9 }) || w.Land.built(x, z, 4) {
			continue
		}
		room := 0.0 // how far short of the wanted distances this place falls
		for _, o := range others {
			want := 40.0
			if w.Rules.Mode == "ctf" { // each side has its own end
				want = 12
			} else if o.CPU != t.CPU {
				want = cpuDistance
			}
			room = math.Min(room, Dist(o.X, o.Z, x, z)-want)
		}
		if room > best {
			best, bx, bz = room, x, z
		}
		if room == 0 {
			break
		}
	}
	t.X, t.Z = bx, bz
	t.Y, t.fall, t.Rise = w.Land.Ground(bx, bz), 0, 0

	// Face roughly towards the nearest other tank.
	t.A = (rand.Float64() - .5) * 2 * math.Pi
	near := math.Inf(1)
	for _, o := range others {
		if d := Dist(o.X, o.Z, bx, bz); d < near {
			near = d
			t.A = math.Remainder(math.Atan2(Wrap(o.X-bx), Wrap(o.Z-bz))+(rand.Float64()-.5)*1.5, 2*math.Pi)
		}
	}
	return best == 0
}

// size is how an obstacle stands in the way.
type size struct {
	half, height, block float64 // block is how near a tank's middle can come
	round               bool
}

func (s Shape) size() size {
	return [...]size{Cube: {3, 5.5, 6.5, false}, Low: {3.6, 2.2, 6.5, false}, Pyramid: {4, 8, 6.5, false},
		Silo: {2.6, 9, 5.4, true}, Dome: {5, 5, 7.8, true}, Tower: {2, 15, 5, false}, Rock: {3.2, 3.2, 5.8, true}, Crate: {1.6, 3, 4.6, false}}[s]
}

// level reports whether a tank at height y could run into it.
func (o Obstacle) level(y float64) bool {
	return y < o.Y+o.Shape.size().height-step && y+clearance > o.Y
}

// covers reports whether a point is inside the obstacle, using its real
// outline at that height.
func (o Obstacle) covers(x, y, z float64) bool {
	size, h := o.Shape.size(), math.Max(0, y-o.Y)
	if h > size.height {
		return false
	}
	half := size.half
	switch o.Shape { // some narrow towards the top
	case Pyramid, Rock:
		half *= 1 - h/size.height
		if o.Shape == Rock {
			half = math.Min(size.half-h*.44, .7+(size.height-h)*1.125)
		}
	case Dome:
		half *= math.Sqrt(1 - h*h/25)
	case Tower:
		half -= h * .12
	}
	dx, dz := Wrap(x-o.X), Wrap(z-o.Z)
	if size.round {
		return math.Hypot(dx, dz) < half+.15
	}
	s, c := math.Sincos(o.A)
	return math.Abs(dx*c-dz*s) < half+.15 && math.Abs(dx*s+dz*c) < half+.15
}

// towards is the climb of a shell from t to a height at a distance.
func (t *Tank) towards(y, d float64) float64 { return (y - t.Y - ShellHeight) / math.Max(d, 1) }

const steepest = .7 // that a gun can point

// elevation is how the gun points up or down. Players only steer: it follows
// the nearest enemy in view close to the sights, or else the slope beneath the tank.
func (w *World) elevation(t *Tank) float64 {
	best := math.Inf(1)
	ahead, _ := w.Land.Slope(t.X, t.Z, t.Y, t.A)
	rise := math.Max(-.4, math.Min(.4, ahead))
	aim := func(x, y, z, radius float64, inView func() bool) {
		d := Dist(x, z, t.X, t.Z)
		if d >= best || d > t.Class.Spec().Range+radius {
			return
		}
		off := math.Remainder(math.Atan2(Wrap(x-t.X), Wrap(z-t.Z))-t.A, 2*math.Pi)
		if up := t.towards(y, d); math.Abs(off) < math.Atan2(radius+2.5, d)+.03 && math.Abs(up) < steepest && inView() {
			best, rise = d, up
		}
	}
	for _, o := range w.Tanks {
		if Hostile(t, o) && o.Dead <= 0 && !w.Hidden(t, o) {
			inView := func() bool { return w.SeesTank(t, o) }
			aim(o.X, o.Y+1.5, o.Z, o.Class.Spec().Radius, inView)
			if t.Using(Zoomed) { // or near the scope's mark for it
				x, y, z := w.Lead(t, o)
				aim(x, y+1.5, z, o.Class.Spec().Radius, inView)
			}
		}
	}
	if s := w.Saucer; s.Live {
		aim(s.X, s.Y+1.7, s.Z, 3, func() bool { return w.Sees(t, s.X, s.Y+1.7, s.Z) })
	}
	if m := w.Missile; m.Live {
		aim(m.X, m.Floor+m.Y+1, m.Z, MissileRadius, func() bool { return w.Sees(t, m.X, m.Floor+m.Y+1, m.Z) })
	}
	return rise
}

// aimed is the shell that t would fire now.
func (w *World) aimed(t *Tank) Shot {
	return Shot{X: t.X, Y: t.Y + ShellHeight, Z: t.Z, A: t.A, Rise: w.elevation(t), Live: true}
}

// settle keeps a tank on the ground, or lets it fall.
func (w *World) settle(t *Tank, dt float64) {
	floor := w.Land.Floor(t.X, t.Z, t.Y)
	if t.Y <= floor+.5 {
		t.Y, t.fall = floor, 0
		return
	}
	t.fall += gravity * dt
	t.Y = math.Max(floor, t.Y-t.fall*dt)
}

// Locked reports whether a shot fired now would score where things stand.
func (w *World) Locked(t *Tank) bool {
	_, h := w.trace(t, w.aimed(t), t.Class.Spec().Range)
	return h.Saucer || h.Missile || h.Tank != nil && Hostile(t, h.Tank) && h.Tank.Shield <= 0 && !h.Tank.guards(t.A) && !w.Hidden(t, h.Tank)
}

type source struct {
	name string
	id   int // tank, or 0
}

// strike hits a tank and reports whether that destroyed it.
func (w *World) strike(t *Tank, by source) bool {
	if t.Boost[Armour] > 0 {
		t.Boost[Armour] = 0
		w.Bursts = append(w.Bursts, Burst{X: t.X, Y: t.Y + ShellHeight, Z: t.Z, Spark: true})
		w.notify("%s lost its armour", t.Name)
		return false
	}
	if t.Damage++; t.Damage < t.Class.Spec().Hits {
		w.Bursts = append(w.Bursts, Burst{X: t.X, Y: t.Y + ShellHeight, Z: t.Z, Spark: true})
		w.notify("%s is damaged", t.Name)
		return false
	}
	w.destroy(t, by)
	return true
}

func (w *World) destroy(t *Tank, by source) {
	t.Deaths++
	w.endStreak(t, by)
	t.Dead, t.Down, t.KilledBy, t.Killer = respawnIn, 0, by.name, by.id
	if !t.CPU && by.id != 0 {
		t.Dead = replayEnds
	}
	w.dropFlag(t)
	w.Bursts = append(w.Bursts, Burst{X: t.X, Y: t.Y, Z: t.Z})
	w.notify("%s destroyed %s", by.name, t.Name)
}

// clash ends two shells that met.
func (w *World) clash(t, o *Tank, x, y, z float64) {
	t.Shot.Live, o.Shot.Live = false, false
	t.call("Shell clash")
	o.call("Shell clash")
	w.Bursts = append(w.Bursts, Burst{X: Wrap(x), Y: y, Z: Wrap(z), Spark: true})
}

const shellMeets = 1.1 // how near two shells must come

// clashes ends shells that will meet during this step. Both are in motion, so
// moving one after the other would let them slip past each other.
func (w *World) clashes(dt float64) {
	velocity := func(t *Tank) (x, y, z float64) {
		s, c := math.Sincos(t.Shot.A)
		v := t.ShellSpeed()
		return s * v, t.Shot.Rise * v, c * v
	}
	for i, t := range w.Tanks {
		for _, o := range w.Tanks[i+1:] {
			if !t.Shot.Live || !o.Shot.Live || !Hostile(t, o) {
				continue
			}
			x, y, z := Wrap(o.Shot.X-t.Shot.X), o.Shot.Y-t.Shot.Y, Wrap(o.Shot.Z-t.Shot.Z)
			tx, ty, tz := velocity(t)
			ox, oy, oz := velocity(o)
			vx, vy, vz := ox-tx, oy-ty, oz-tz
			at := math.Max(0, math.Min(dt, -(x*vx+y*vy+z*vz)/math.Max(vx*vx+vy*vy+vz*vz, 1e-9)))
			if math.Hypot(x+vx*at, z+vz*at) >= shellMeets || math.Abs(y+vy*at) >= shellMeets {
				continue
			}
			// Unless one of them hits something first.
			if _, h := w.trace(t, t.Shot, t.ShellSpeed()*at); h != (Hit{}) {
				continue
			}
			if _, h := w.trace(o, o.Shot, o.ShellSpeed()*at); h != (Hit{}) {
				continue
			}
			w.clash(t, o, t.Shot.X+tx*at+(x+vx*at)/2, t.Shot.Y+ty*at+(y+vy*at)/2, t.Shot.Z+tz*at+(z+vz*at)/2)
		}
	}
}

func (w *World) moveShot(t *Tank, length float64) {
	x0, y0, z0 := t.Shot.X, t.Shot.Y, t.Shot.Z
	s, h := w.trace(t, t.Shot, length)
	t.Shot = s
	dx, dy, dz := Wrap(s.X-x0), s.Y-y0, Wrap(s.Z-z0)
	span := math.Max(dx*dx+dy*dy+dz*dz, 1e-9)
	for _, o := range w.Tanks {
		if !Hostile(t, o) || !o.Shot.Live {
			continue
		}
		ox, oy, oz := Wrap(o.Shot.X-x0), o.Shot.Y-y0, Wrap(o.Shot.Z-z0)
		u := math.Max(0, math.Min(1, (ox*dx+oy*dy+oz*dz)/span))
		if math.Hypot(ox-dx*u, oz-dz*u) < shellMeets && math.Abs(oy-dy*u) < shellMeets {
			w.clash(t, o, x0+dx*u, y0+dy*u, z0+dz*u)
			return
		}
	}
	bonus := func(points int, what string) {
		t.Points += points
		t.Hits++
		t.scoreHit(true)
		w.Bursts = append(w.Bursts, Burst{X: s.X, Y: s.Y - 1, Z: s.Z})
		w.notify("%s shot down %s", t.Name, what)
	}
	switch {
	case h.Saucer:
		w.Saucer.Live = false
		t.Damage, t.Cool = 0, 0
		t.Boost[Rapid] = max(t.Boost[Rapid], PickupTime[Rapid])
		t.Boost[Radar] = max(t.Boost[Radar], 15)
		bonus(saucerPoints, "the saucer")
		t.call("Saucer bonus: rapid fire + radar")
	case h.Missile:
		w.Missile.Live = false
		bonus(missilePoints, "a missile")
	case h.Tank != nil && Hostile(t, h.Tank) && h.Tank.Shield <= 0 && !h.Tank.guards(s.A):
		t.Hits++
		t.Shot.Live = false
		kill := w.strike(h.Tank, source{t.Name, t.ID})
		t.scoreHit(kill)
		if kill {
			w.scoreKill(t, s.Gone)
			w.checkWin(t)
		}
	case h.Tank != nil || h.Wall:
		if h.Tank != nil && h.Tank.Shield <= 0 && Hostile(t, h.Tank) { // so its front shield did it
			h.Tank.blockShot()
		}
		// walls, teammates and shields stop shells
		// Set the spark just in front of the face so it is not hidden.
		sin, cos := math.Sincos(s.A)
		w.Bursts = append(w.Bursts, Burst{X: Wrap(s.X - sin*.5), Y: s.Y + .1, Z: Wrap(s.Z - cos*.5), Spark: true})
	case t.Shot.Gone < t.Class.Spec().Range:
		return
	}
	t.Shot.Live = false
}
