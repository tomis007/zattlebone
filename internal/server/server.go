// Package server lets people play over SSH.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"

	"golang.org/x/crypto/ssh"
)

// Server lets anyone who connects over SSH into the game, and nothing else:
// no shell, no commands, no forwarding.
type Server struct {
	world  *game.World
	config *ssh.ServerConfig
	fps    int
	log    *slog.Logger
	conns  atomic.Int64 // numbers connections in the log
	opt    Options
	store  *scores.Store

	mu    sync.Mutex
	ticks map[chan struct{}]bool
	guard *Guard
	perIP map[string]int // open connections
	total int
	wg    sync.WaitGroup // running sessions

	admins   keyFile
	players  keyFile
	crashed  time.Time         // the game itself, last
	asked    map[string]string // keys of those asked for another, by address
	single   map[string]bool   // keys whose clients could not go on after that
	guests   map[*guest]bool
	line     *lineup
	bans     map[string]time.Time // by key
	stop     context.CancelFunc   // set by Serve
	stopping context.CancelFunc   // ends a countdown
}

// Options are the server's settings.
type Options struct {
	FPS   int
	Idle  time.Duration
	PerIP int
	Rules game.Rules

	// Keys asks players for their SSH keys, to keep their records. Any key
	// will do, and those without one may still play.
	Keys   bool
	Admins string // file of public keys that may give admin commands

	// Players is a file of public keys. If set, only they and admins get in.
	Players string
	Rate    int // most bytes a second to send to each player; 0 for no limit

	waits waits // shorter in tests
}

// waits are how long the server is patient. Zero means the usual.
type waits struct {
	hello time.Duration // for a sign of SSH at all
	begin time.Duration // for a session, and for it to start something
	write time.Duration // for a terminal to take a frame
	start time.Duration // for a key before the game
	turn  time.Duration // to take a place kept in the game
}

const maxConns = 64

var (
	errNotInvited = errors.New("not an invited player")
	errNotAdmin   = errors.New("not an admin")
)

// New makes a server; Serve runs it.
func New(key ssh.Signer, opt Options, store *scores.Store, log *slog.Logger) *Server {
	for _, d := range []*time.Duration{&opt.waits.hello, &opt.waits.begin, &opt.waits.write} {
		if *d == 0 {
			*d = 10 * time.Second
		}
	}
	if opt.waits.start == 0 {
		opt.waits.start = startWait
	}
	if opt.waits.turn == 0 {
		opt.waits.turn = turnWait
	}
	w := game.NewWorld()
	w.Rules = opt.Rules
	w.OnResult = func(r game.Result) {
		if r.Points > 0 {
			store.AddScore(r.Key, r.Name, r.Points)
		}
		won := 0
		if r.Won {
			won = 1
		}
		with := map[string]int{}
		for c, n := range r.KillsBy {
			with[game.Class(c).String()] = n
		}
		store.AddResult(r.Key, scores.Record{Name: r.Name, Tank: r.Class.String(), Wins: won, Kills: r.Kills, Deaths: r.Deaths,
			Shots: r.Shots, Hits: r.Hits, Captures: r.Captures, Best: r.Points,
			Streak: r.Streak, Longest: r.Longest, KillsWith: with})
	}
	if opt.Keys {
		w.Standing = func(key string) (string, int) {
			r := store.Record(key)
			rank, _ := r.Rank()
			return rank, r.Dailies
		}
	}
	var s *Server
	game.Prepare()
	c := &ssh.ServerConfig{NoClientAuth: true, ServerVersion: "SSH-2.0-zattlebone"}
	if opt.Keys {
		// Everyone gets in. Turning down the first, empty attempt makes clients
		// offer a key; those without one come in by the last way, which asks
		// nothing.
		c.NoClientAuth = false
		c.MaxAuthTries = 20 // some people have many keys, and there is nothing to guess
		c.PublicKeyCallback = func(from ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			key := ssh.FingerprintSHA256(k)
			if !s.mayPlay(key) { // the client may have another
				return nil, errNotInvited
			}
			perms := &ssh.Permissions{Extensions: map[string]string{"key": key}}
			if s.isAdmin(key) || !s.anyAdmin() || !s.askAgain(from.RemoteAddr().String(), key) {
				return perms, nil
			}
			// Clients stop at the first key that is taken, but an admin may have
			// several. So ask for another: an admin's counts instead of this one,
			// and without one the last way in, which asks nothing, keeps this.
			return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
				PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
					if other := ssh.FingerprintSHA256(k); s.isAdmin(other) {
						return &ssh.Permissions{Extensions: map[string]string{"key": other}}, nil
					}
					return nil, errNotAdmin
				},
				KeyboardInteractiveCallback: func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					return perms, nil
				},
			}}
		}
		c.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if opt.Players != "" {
				ask("", "This game is for invited players. Send your public SSH key to whoever runs it.", nil, nil)
				return nil, errNotInvited
			}
			return nil, nil
		}
	}
	c.AddHostKey(key)
	s = &Server{world: w, config: c, fps: opt.FPS, opt: opt, store: store, log: log, ticks: map[chan struct{}]bool{}, perIP: map[string]int{}, guard: NewGuard(),
		guests: map[*guest]bool{}, line: newLineup(game.MaxPlayers, w.Online), bans: map[string]time.Time{}, asked: map[string]string{}, single: map[string]bool{}, stop: func() {}}
	return s
}

// askAgain notes that a client is asked for another key, unless that is known to
// fail: some are set up to use nothing but keys, and then have no way in.
func (s *Server) askAgain(addr, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.single[key] {
		return false
	}
	s.asked[addr] = key
	return true
}

// answered is for when a client got in or gave up. If it gave up after being
// asked for another key, its next try will do without.
func (s *Server) answered(addr string, in bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.asked[addr]
	delete(s.asked, addr)
	if ok && !in {
		if len(s.single) >= 1000 { // keys cost nothing to make
			clear(s.single)
		}
		s.single[key] = true
	}
}

// ipGroup is what the per-address limit counts by. One IPv6 customer has a
// whole /64, so those count together.
func ipGroup(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}

// wideGroup is the /48 around an IPv6 group. One customer can be given that
// much, so it gets its own, looser limit. IPv4 has none.
func wideGroup(group string) string {
	p, err := netip.ParsePrefix(group)
	if err != nil {
		return ""
	}
	p, _ = p.Addr().Prefix(48)
	return p.String()
}

// admit counts a connection. polite means there is time to explain a refusal.
func (s *Server) admit(group string) (ok, polite bool, release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	wide, n := wideGroup(group), s.perIP[group]
	if s.total >= maxConns || s.opt.PerIP > 0 && (n >= s.opt.PerIP+2 || wide != "" && s.perIP[wide] >= 3*(s.opt.PerIP+2)) {
		return false, false, func() {}
	}
	count := func(by int) {
		s.total += by
		for _, g := range []string{group, wide} {
			if g == "" {
				continue
			}
			if s.perIP[g] += by; s.perIP[g] == 0 {
				delete(s.perIP, g)
			}
		}
	}
	count(1)
	return s.opt.PerIP == 0 || n < s.opt.PerIP, true, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		count(-1)
	}
}

// contain keeps a crash in one connection, or while saving, from ending the game
// for everyone. Use it with defer.
func contain(log *slog.Logger, what string) {
	if p := recover(); p != nil {
		log.Error(what+" crashed", "err", p, "stack", string(debug.Stack()))
	}
}

func (s *Server) saver(ctx context.Context) {
	save := func() {
		defer contain(s.log, "saving")
		s.guard.Forget(time.Now())
		if err := s.store.Save(); err != nil {
			s.log.Error("could not save scores", "err", err)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
			save()
		}
	}
}

// Serve runs the game until ctx ends, then lets players' screens be restored.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	s.stop = cancel
	s.mu.Unlock()
	go s.clock(ctx)
	go s.saver(ctx)
	defer func() {
		s.world.RecordScores() // of anyone whose session is stuck
		if err := s.store.Save(); err != nil {
			s.log.Error("could not save scores", "err", err)
		}
	}()
	go func() { <-ctx.Done(); l.Close() }()
	for {
		c, err := l.Accept()
		if ctx.Err() != nil {
			done := make(chan struct{})
			go func() { s.wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
			return nil
		}
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			s.log.Error("accept failed", "err", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.handle(ctx, c)
	}
}

// step advances the game. Should that crash, a new round begins: whatever was
// wrong is most likely gone then. If it is not, the server stops, which at least
// saves the scores.
func (s *Server) step(dt float64, now time.Time) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		s.log.Error("game crashed", "err", p, "stack", string(debug.Stack()))
		again := now.Sub(s.crashed) < 10*time.Second
		s.crashed = now
		defer func() {
			if recover() != nil || again {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.stop()
			}
		}()
		if !again {
			s.world.Change(func(*game.Rules) {})
		}
	}()
	s.world.Step(dt)
}

// clock advances the game, then tells every session to draw that moment.
func (s *Server) clock(ctx context.Context) {
	t := time.NewTicker(time.Second / time.Duration(s.fps))
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.step(min(now.Sub(last).Seconds(), .1), now)
			last = now
			s.mu.Lock()
			for c := range s.ticks {
				select {
				case c <- struct{}{}:
				default: // still busy with the previous frame
				}
			}
			s.mu.Unlock()
		}
	}
}

func (s *Server) handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	start := time.Now()
	ip, port, _ := net.SplitHostPort(c.RemoteAddr().String())
	number := s.conns.Add(1)
	log := s.log.With("conn", number, "ip", ip)
	defer contain(log, "connection")
	group := ipGroup(ip)
	if s.guard.Blocked(group, start) {
		return // already logged when the block began
	}
	if ok, first := s.guard.Visit(group, start); !ok {
		if first {
			log.Warn("refused", "reason", "connecting too often")
		}
		return
	}
	// strike counts something no player does. Enough of them bring a block.
	strike := func(what string) {
		if s.guard.Strike(group, time.Now()) {
			log.Warn("address blocked", "for", blockFor.String(), "last", what)
		}
	}
	allowed, polite, release := s.admit(group)
	defer release()
	if !polite {
		log.Warn("refused", "reason", "too many connections")
		return
	}
	c.SetDeadline(start.Add(s.opt.waits.hello))
	hello := &helloConn{Conn: c, start: start}
	conn, chans, reqs, err := ssh.NewServerConn(hello, s.config)
	s.answered(c.RemoteAddr().String(), err == nil)
	if err != nil { // port scanners and the like
		log.Warn("connection failed", "port", port, "err", brief(err.Error(), 200))
		// People back out at the "are you sure" question; that is no attack.
		if !hello.ssh {
			strike("not SSH")
		}
		return
	}
	defer conn.Close()
	// The username is whatever the client sent; the logger quotes it.
	log = log.With("user", conn.User()[:min(len(conn.User()), 64)])
	log.Info("connected", "port", port, "client", string(conn.ClientVersion()))
	who := &guest{conn: number, ip: ip, group: group, name: conn.User()}
	if conn.Permissions != nil { // only of the key that was really proven
		who.key = conn.Permissions.Extensions["key"]
	}
	if who.key != "" {
		log = log.With("key", who.key)
	}
	defer func() { log.Info("disconnected", "duration", since(start)) }()
	c.SetDeadline(time.Time{})
	go ssh.DiscardRequests(reqs)
	gone := make(chan struct{})
	defer close(gone)
	go keepAlive(conn, gone)
	// Players open a session at once; do not hold a place for anything else.
	quiet := time.AfterFunc(s.opt.waits.begin, func() {
		strike("no session")
		conn.Close()
	})
	defer quiet.Stop()
	opened := false
	for nc := range chans {
		if nc.ChannelType() != "session" {
			log.Warn("refused", "request", nc.ChannelType()[:min(len(nc.ChannelType()), 64)])
			strike("tried forwarding")
			nc.Reject(ssh.UnknownChannelType, "this server only plays Zattlebone")
			return // no second try on this connection
		}
		if opened { // one tank per connection, or the address limit means nothing
			nc.Reject(ssh.ResourceShortage, "already playing on this connection")
			continue
		}
		opened = true
		quiet.Stop()
		ch, reqs, err := nc.Accept()
		if err != nil {
			return
		}
		go s.session(ctx, log, conn, who, allowed, strike, ch, reqs)
	}
}

// keepAlive drops connections that have silently died, freeing their tank.
func keepAlive(conn ssh.Conn, gone <-chan struct{}) {
	for {
		select {
		case <-gone:
			return
		case <-time.After(10 * time.Second):
		}
		dead := time.AfterFunc(20*time.Second, func() { conn.Close() })
		_, _, err := conn.SendRequest("keepalive@openssh.com", true, nil)
		dead.Stop()
		if err != nil {
			return
		}
	}
}

// clampSize keeps a terminal within the limits.
func clampSize(cols, rows uint32) *Size {
	return &Size{int(min(cols, maxCols)), int(min(rows, maxRows))}
}

func (s *Server) session(ctx context.Context, log *slog.Logger, conn *ssh.ServerConn, who *guest, allowed bool, strike func(string), ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer contain(log, "connection")
	defer ch.Close()
	size := &atomic.Pointer[Size]{}
	started, termName := false, ""
	var once sync.Once
	begun := make(chan struct{})
	defer once.Do(func() { close(begun) })
	defer func() {
		if !started { // closed without playing: do not hold a place for it
			conn.Close()
		}
	}()
	go func() { // a session that never starts anything is not a player
		select {
		case <-begun:
		case <-time.After(s.opt.waits.begin):
			strike("empty session")
			conn.Close()
		}
	}()
	for r := range reqs {
		ok := false
		switch r.Type {
		case "pty-req":
			var p struct {
				Term             string
				Cols, Rows, W, H uint32
				Modes            string
			}
			if ok = ssh.Unmarshal(r.Payload, &p) == nil; ok {
				size.Store(clampSize(p.Cols, p.Rows))
				termName = p.Term[:min(len(p.Term), 64)]
			}
		case "window-change":
			var p struct{ Cols, Rows, W, H uint32 }
			if ok = ssh.Unmarshal(r.Payload, &p) == nil; ok {
				size.Store(clampSize(p.Cols, p.Rows))
			}
		case "shell", "exec":
			if started {
				break
			}
			var p struct{ Command string }
			if r.Type == "exec" {
				ssh.Unmarshal(r.Payload, &p)
			}
			started, ok = true, true
			once.Do(func() { close(begun) })
			if r.WantReply { // first, as a quick command may close the channel
				r.Reply(true, nil)
				r.WantReply = false
			}
			log := log.With("term", termName)
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				// Closing the connection too frees its place, after a moment for
				// the goodbye to arrive.
				defer func() { time.AfterFunc(2*time.Second, func() { conn.Close() }) }()
				status := s.play(ctx, log, who, allowed, strike, &playerChannel{ch, conn, s.opt.waits.write}, size, strings.TrimSpace(p.Command))
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
				ch.Close()
			}()
		}
		if r.WantReply {
			r.Reply(ok, nil)
		}
	}
}

func (s *Server) play(ctx context.Context, log *slog.Logger, who *guest, allowed bool, strike func(string), ch ssh.Channel, size *atomic.Pointer[Size], command string) (status uint32) {
	defer func() {
		if p := recover(); p != nil { // one broken session must not end the game
			log.Error("session crashed", "err", p, "stack", string(debug.Stack()))
			status = 1
		}
	}()
	user := who.name
	if s.banned(who.key) || s.guard.Blocked(who.group, time.Now()) {
		log.Warn("refused", "reason", "banned")
		fmt.Fprint(ch, "You are banned from this server.\r\n")
		return 1
	}
	admin := s.isAdmin(who.key)
	if rest, ok := strings.CutPrefix(command+" ", "admin "); ok && admin {
		fmt.Fprint(ch, strings.ReplaceAll(s.admin(who, rest), "\n", "\r\n")+"\r\n")
		return 0
	} else if ok { // most likely an admin whose client offered another key first
		log.Warn("refused", "reason", "not an admin")
		fmt.Fprint(ch, "Your key is not in the admins file. If you have several, choose one: ssh -o IdentitiesOnly=yes -i KEYFILE ...\r\n")
		return 1
	}
	if command != "" {
		log.Warn("refused", "command", command[:min(len(command), 200)])
		// One short word is a slip; more is a break-in attempt.
		if len(command) > 12 || strings.ContainsAny(command, " /;|&$") {
			strike("tried a command")
		}
		fmt.Fprint(ch, "Unknown command. Connect without one to play.\r\n")
		return 1
	}
	if size.Load() == nil {
		log.Warn("refused", "reason", "no terminal")
		fmt.Fprint(ch, "Zattlebone needs a terminal: add -t to your ssh command.\r\n")
		return 1
	}
	if !allowed {
		log.Warn("refused", "reason", "too many from this address")
		fmt.Fprintf(ch, "Only %d players can join from one address.\r\n", s.opt.PerIP)
		return 1
	}
	ctx, disconnect := context.WithCancelCause(ctx)
	defer disconnect(nil)
	who.disconnect = disconnect
	label := s.enter(who)
	defer s.exit(who)
	defer s.line.leave(who)
	ticks := make(chan struct{}, 1)
	s.mu.Lock()
	s.ticks[ticks] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.ticks, ticks)
		s.mu.Unlock()
	}()

	z := size.Load()
	log.Info("start screen", "size", fmt.Sprintf("%dx%d", z.Cols, z.Rows))
	name, start, reason := game.CleanName(user), time.Now(), "crashed"
	sess := &Session{conn: ch, size: size, ticks: ticks, world: s.world,
		name: name, user: label, fps: s.fps, rate: s.opt.Rate, idle: s.opt.Idle, patience: s.opt.waits.start, turn: s.opt.waits.turn, store: s.store, key: who.key, keys: s.opt.Keys, class: game.ClassNamed(s.store.Record(who.key).Tank)}
	if admin {
		sess.admin = &console{server: s, by: who}
	}
	sess.join = func() bool {
		var id int
		var final string
		ok := s.line.join(who, func() (ok bool) {
			id, final, ok = s.world.JoinAs(user, who.key, sess.class)
			return ok
		})
		if ok {
			sess.id, name, start = id, final, time.Now()
			s.named(who, final)
			log = log.With("name", name)
			log.Info("joined", "tank", sess.class.String())
		}
		return ok
	}
	sess.look = func() spot {
		now := s.line.look(who)
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, g := range now.line {
			now.names = append(now.names, g.name)
		}
		return now
	}
	sess.wait = func() {
		s.line.wait(who)
		log.Info("waiting in line")
	}
	// Their place is free at once, however long the goodbye takes to arrive.
	var kills, deaths, points int
	sess.gone = sync.OnceFunc(func() {
		s.line.leave(who)
		if sess.id != 0 {
			kills, deaths, points = s.world.Leave(sess.id)
		}
	})
	defer func() {
		sess.gone()
		if sess.id == 0 {
			log.Info("never started", "reason", reason)
			return
		}
		log.Info("left", "reason", reason, "duration", since(start), "kills", kills, "deaths", deaths, "points", points)
		fmt.Fprintf(ch, "Thanks for playing, %s. Kills: %d. Deaths: %d. Score: %d.\r\n", name, kills, deaths, points)
	}()

	err := sess.Run(ctx)
	status = 1
	switch {
	case errors.Is(err, errIdle):
		reason = "idle"
		fmt.Fprint(ch, "You were away too long, so your tank was removed.\r\n")
	case errors.Is(err, errMissed):
		reason = "missed their turn"
		fmt.Fprint(ch, "You did not start in time, so your place went to the next in line.\r\n")
	case errors.Is(err, errNoAnswer):
		reason = "terminal did not answer"
		strike(reason)
		fmt.Fprint(ch, "Your terminal did not answer, so the game cannot start.\r\n")
	case errors.Is(err, errNoStart):
		reason = "nobody pressed start"
		fmt.Fprint(ch, "You were away too long. Connect again to play.\r\n")
	case errors.Is(context.Cause(ctx), errKicked):
		reason = "kicked"
		fmt.Fprint(ch, "An admin removed you from the game.\r\n")
	case errors.Is(context.Cause(ctx), errBanned):
		reason = "banned"
		fmt.Fprint(ch, "An admin banned you from this server.\r\n")
	case ctx.Err() != nil:
		reason, status = "server stopped", 0
	case err != nil:
		reason = "connection lost"
	default:
		reason, status = "quit", 0
	}
	return status
}

// brief shortens text that a stranger controls.
func brief(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func since(t time.Time) string { return time.Since(t).Round(time.Second).String() }
