package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/render"
	"zattlebone/internal/scores"
	"zattlebone/internal/term"
)

// Size is a terminal's size in characters.
type Size struct{ Cols, Rows int }

var (
	errIdle     = errors.New("idle")
	errMissed   = errors.New("missed their turn")
	errNoAnswer = errors.New("terminal did not answer")
	errNoStart  = errors.New("nobody pressed start")
)

const (
	helpTime   = 20 * time.Second // that the keys stay on screen at first
	startWait  = time.Minute      // how long the screens before the game wait for a key
	turnWait   = 20 * time.Second // to start, for the next in line
	inputRate  = 8192             // bytes a second
	inputBurst = 4 * time.Second
	escAgain   = 3 * time.Second        // to press Esc a second time
	escWait    = 200 * time.Millisecond // for the rest of a key's sequence

	// The game looks best at this size. Larger terminals get this much and a
	// margin, as each costs much to draw and send.
	maxCols, maxRows = 266, 80
)

// Session is one player's terminal.
type Session struct {
	conn  io.ReadWriter
	size  *atomic.Pointer[Size]
	ticks <-chan struct{}
	world *game.World
	id    int // 0 until the player starts
	name  string
	user  string     // as given to ssh
	class game.Class // chosen on the start screen
	fps   int
	rate  int           // most bytes a second to send; 0 for no limit
	idle  time.Duration // 0 never removes anyone
	store *scores.Store
	key   string      // fingerprint, or empty
	keys  bool        // whether records are kept at all
	admin *console    // nil for players
	join  func() bool // puts the player in the game and sets id
	look  func() spot // how full the game is, and the line for it
	wait  func()      // gets in that line
	gone  func()      // frees their place, in the game or in line

	patience time.Duration // for a key before the game
	turn     time.Duration // to take a place kept in it
}

// packet is some input, and when it came.
type packet struct {
	b  []byte
	at time.Time
}

// small reports whether the window is too small to join.
func (s *Session) small() bool {
	z := s.size.Load()
	return z.Cols < render.MinCols || z.Rows < render.MinRows
}

// Run plays until the player quits, the connection drops or ctx ends.
func (s *Session) Run(ctx context.Context) error {
	// There is room for what comes while a frame is stuck on its way out.
	input, done := make(chan packet, 64), make(chan struct{})
	defer close(done)
	go func() {
		defer close(input)
		var paid time.Time
		for {
			b := make([]byte, 1024)
			n, err := s.conn.Read(b)
			if err != nil {
				return
			}
			select {
			case input <- packet{b[:n], time.Now()}:
			case <-done:
				return
			}
			// Nobody types this fast: slow down floods, allowing bursts.
			now := time.Now()
			if paid.Before(now.Add(-inputBurst)) {
				paid = now.Add(-inputBurst)
			}
			paid = paid.Add(time.Duration(n) * time.Second / inputRate)
			if ahead := paid.Sub(now); ahead > 0 {
				select {
				case <-time.After(ahead):
				case <-done:
					return
				}
			}
		}
	}()

	if _, err := io.WriteString(s.conn, term.EnterScreen+term.Probe); err != nil {
		return err
	}
	defer io.WriteString(s.conn, term.LeaveScreen)
	defer s.gone() // before that, as it may take a while

	var replies []string
	var rest []byte
	timeout := time.After(8 * time.Second)
probing:
	for {
		select {
		case p, ok := <-input:
			if !ok {
				return io.EOF
			}
			var got []string
			_, got, rest = term.ParseInput(append(rest, p.b...))
			if len(rest) > 4096 {
				return errNoAnswer
			}
			replies = append(replies, got...)
			for _, r := range got {
				if term.IsDeviceReply(r) {
					break probing
				}
			}
		case <-timeout: // every terminal answers; scanners do not
			return errNoAnswer
		case <-ctx.Done():
			return nil
		}
	}
	releases := false
	for _, r := range replies {
		var flags int
		if strings.HasSuffix(r, "u") {
			fmt.Sscanf(r, "[?%du", &flags)
			releases = flags&2 != 0
		}
	}

	controls, enc := NewControls(releases), &term.Encoder{}
	var frame *render.Frame
	var out bytes.Buffer
	var drawn Size
	var resized time.Time
	var net link
	var free time.Time // when the rate allows another frame
	screen, beep, heard, restAt := 0, false, time.Now(), time.Time{}
	began := time.Now()
	lastKey, turn, sounds := began, 0, [2]int{}
	shown, count, since := 0, 0, time.Now()
	round, down := 0, false // as last seen, to stop a latched W on a fresh start

	// The welcome comes before the start screen, until a key is pressed.
	asking := true
	var line spot        // as last seen
	var turnAt time.Time // when a place was kept for them
	var joined time.Time

	var panel int      // rows the admin console takes
	var written string // what it shows

	// esc closes an open screen, or reports whether Esc ends the game: during play only the second time, as
	// it is easy to hit, and a key cut in two by the network looks the same. The same goes for a place in line.
	var asked time.Time
	esc := func(now time.Time) bool {
		if screen > 0 {
			screen = 0
			return false
		}
		sure := s.id == 0 && line.place == 0 && !line.kept || now.Sub(asked) < escAgain
		asked = now
		return sure
	}

	// handle deals with input, which came at some time before now, and reports
	// whether the player quit.
	handle := func(b []byte, at, now time.Time) (quit bool, err error) {
		waiting := len(rest) > 0
		var keys []term.Key
		var got []string
		keys, got, rest = term.ParseInput(append(rest, b...))
		if len(rest) > 4096 {
			rest = nil // no key or answer is that long
		}
		if !waiting || len(keys)+len(got) > 0 {
			restAt = now
		}
		for _, k := range keys {
			if at.After(lastKey) {
				lastKey = at
			}
			if asking || s.id == 0 && s.small() {
				switch {
				case k.Release:
				case k.Name == "quit":
					return true, nil
				case k.Name == "esc":
					if esc(now) {
						return true, nil
					}
				case s.small(): // they cannot go on
				case line.place > 0: // nothing to do but wait
				case s.look().full:
					s.wait()
					line = s.look()
				default:
					asking, frame, resized = false, nil, time.Time{} // the start screen is drawn afresh, at once
				}
				continue
			}
			if s.admin != nil && s.admin.open && k.Name != "quit" {
				if k.Release {
					controls.Handle(k, now)
				} else {
					s.admin.key(k)
				}
				continue
			}
			if s.admin != nil && s.id != 0 && !k.Release && (k.Text == "/" || k.Text == ":") && s.admin.allowed() {
				s.admin.open, s.admin.line, s.admin.answer = true, "", nil
				controls.ReleaseAll()
				continue
			}
			if s.id == 0 && !k.Release && (k.Name == "a" || k.Name == "d") {
				step := 1
				if k.Name == "a" {
					step = len(game.Classes) - 1
				}
				s.class = game.Classes[(slices.Index(game.Classes, s.class)+step)%len(game.Classes)]
				continue
			}
			if !k.Release && !k.Repeat {
				switch k.Name {
				case "quit": // Ctrl+C
					return true, nil
				case "esc":
					if esc(now) {
						return true, nil
					}
				case "c":
					if s.id != 0 {
						s.class = game.Classes[(slices.Index(game.Classes, s.class)+1)%len(game.Classes)]
						s.world.Choose(s.id, s.class)
					}
				case "space", "enter":
					if s.id == 0 {
						if !s.join() { // others were quicker, so back to the welcome to wait
							s.wait()
							line = s.look()
							asking, screen, frame, resized = true, 0, nil, time.Time{}
							continue
						}
						screen, joined = 0, now
						round = s.world.Snapshot().Round // a W from now on counts
						continue                         // starting must not also fire
					}
				case "tab":
					if screen = (screen + 1) % (render.ControlsScreen + 1); s.id == 0 && screen > 0 {
						screen = render.ControlsScreen // the only one before the game
					}
				case "b":
					beep = !beep
				case "r":
					s.world.Point(s.id)
				}
			}
			controls.Handle(k, now)
		}
		for _, r := range got {
			if n, ok := term.ParsePong(r); ok {
				if net.pong(n, now) {
					heard = now
				}
			} else if r == "[O" { // lost focus: releases will not arrive
				controls.ReleaseAll()
			}
		}
		return false, nil
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case p, ok := <-input:
			if !ok {
				return io.EOF
			}
			now := time.Now()
			if quit, err := handle(p.b, p.at, now); quit || err != nil {
				return err
			}
			if s.id != 0 { // at once, to be in time for the next step
				s.world.SetInput(s.id, controls.Input(now))
			}
			continue
		case <-s.ticks:
		}

		now := time.Now()
		// Whatever is waiting comes before any judgement of who is away.
		for more := true; more; {
			select {
			case p, ok := <-input:
				if !ok {
					return io.EOF
				}
				if quit, err := handle(p.b, p.at, now); quit || err != nil {
					return err
				}
			default:
				more = false
			}
		}
		if len(rest) > 0 && now.Sub(restAt) > escWait {
			// Nothing more is coming. Escape bytes alone are the Esc key;
			// anything else was Alt with a key, and what followed is input.
			after := bytes.Clone(rest[min(2, len(rest)):])
			if len(bytes.Trim(rest, "\x1b")) == 0 {
				if restAt.After(lastKey) {
					lastKey = restAt
				}
				for range rest { // perhaps pressed twice
					if s.admin != nil && s.admin.open {
						s.admin.open = false
					} else if esc(now) {
						return nil
					}
				}
				after = nil
			}
			rest = nil
			if quit, err := handle(after, restAt, now); quit || err != nil {
				return err
			}
		}
		if in := controls.Input(now); s.id != 0 {
			s.world.SetInput(s.id, in)
		} else {
			line = s.look()
			switch {
			case line.kept && turnAt.IsZero(): // their turn has come
				asking, frame, resized = false, nil, time.Time{}
				turnAt, lastKey = now, now
				if _, err := io.WriteString(s.conn, "\a"); err != nil { // they may be looking elsewhere
					return err
				}
			case line.kept && now.Sub(turnAt) > s.turn:
				return errMissed
			case now.Sub(lastKey) > s.patience: // in line too, or the others would wait for nobody
				return errNoStart
			}
		}
		away := now.Sub(lastKey)
		seconds := func(d time.Duration) int { return int(math.Ceil(d.Seconds())) }
		if s.id != 0 && s.idle > 0 && away > s.idle {
			return errIdle
		}
		if now.Before(free) {
			continue
		}
		if !net.ready(s.fps) {
			if now.Sub(heard) < 3*time.Second {
				continue
			}
			net.sent, heard = nil, now
		}
		net.remeasure(now)
		turn++
		if asking && turn%2 != 0 || !asking && s.id == 0 && turn%3 != 0 {
			continue // less speed before the game
		}

		size := *s.size.Load()
		if size.Cols < 1 || size.Rows < 2 {
			continue
		}
		out.Reset()
		was := panel
		if panel = s.admin.panelRows(size.Rows); panel > 0 { // the picture gets the rest
			size.Rows -= panel
		}
		if frame == nil || size != drawn {
			if panel == was && now.Sub(resized) < 250*time.Millisecond {
				continue // a window being dragged; wait for it to settle
			}
			resized = now
			out.WriteString("\x1b[2J")
			written = ""
			// The bottom row stays free, so that nothing ever scrolls the screen.
			frame, drawn = render.NewFrame(size.Cols*2, (size.Rows-1)*4), size
		}
		snap := s.world.Snapshot()
		me := snap.Find(s.id)
		if me == nil && s.id != 0 {
			return nil
		}
		if me != nil {
			if round != snap.Round || me.Dead > 0 && !down {
				controls.Park()
			}
			round, down = snap.Round, me.Dead > 0
		}
		ui := render.UI{Screen: screen, Status: fmt.Sprintf("%s  %d fps  %d ms", snap.Arena, shown, (net.best + net.lag).Milliseconds())}
		ui.Help = me != nil && now.Sub(joined) < helpTime
		if beep {
			ui.Status += "  beep on"
		}
		if me == nil || screen == 2 || snap.Over > 0 {
			ui.Scores = s.store.Scores()
		}
		if s.key != "" && (me == nil || screen == 3) {
			r := s.store.Record(s.key)
			ui.Record = &r
		}
		ui.Keys, ui.Key, ui.Class = s.keys, s.key, s.class
		switch {
		case s.id != 0 && now.Sub(asked) < escAgain:
			ui.Note = "Press Esc again to quit"
		case s.idle > 0 && away >= s.idle-30*time.Second && away >= s.idle/2:
			ui.Note = fmt.Sprintf("Still there? Press any key: %d s", seconds(s.idle-away))
		}
		if me == nil {
			ui.Note = ""
			switch {
			case (line.kept || line.place > 0) && now.Sub(asked) < escAgain:
				ui.Note = "Press Esc again to leave the line"
			case line.kept:
				ui.Note = fmt.Sprintf("Your turn! Press space within %d s", seconds(s.turn-now.Sub(turnAt)))
			case away >= s.patience/2:
				ui.Note = fmt.Sprintf("Still there? Press any key: %d s", seconds(s.patience-away))
			case line.full && !asking:
				ui.Note = "The game is full: press space to join the line"
			}
		}
		if asking || me == nil && s.small() {
			full := *s.size.Load()
			lobby := render.Lobby{Online: snap.Players(), Max: game.MaxPlayers, Joining: line.keeps, Full: line.full, Place: line.place, Line: line.names, Note: ui.Note}
			render.RenderWelcome(frame, printable(s.user, 32), full.Cols, full.Rows, maxCols, maxRows, lobby, now.Sub(began).Seconds())
		} else if me == nil {
			render.RenderTitle(frame, snap, s.name, ui)
		} else {
			render.Render(frame, snap, me, ui)
		}
		if me == nil {
			sounds = [2]int{}
		} else if now := [2]int{me.Deaths, me.Points}; now != sounds {
			if beep && (now[0] > sounds[0] || now[1] > sounds[1]) {
				out.WriteByte(7)
			}
			sounds = now
		}
		enc.Encode(&out, frame)
		if panel > 0 {
			if text := s.admin.draw(size.Rows+1, panel, size.Cols); text != written {
				out.WriteString(text)
				written = text
			}
		}
		if len(net.sent) == 0 {
			heard = now
		}
		out.WriteString(term.Ping(net.send(now, min(size.Cols, 200))))
		if _, err := s.conn.Write(out.Bytes()); err != nil {
			return err
		}
		if s.rate > 0 {
			if early := now.Add(-250 * time.Millisecond); free.Before(early) { // allows short bursts
				free = early
			}
			free = free.Add(time.Duration(out.Len()) * time.Second / time.Duration(s.rate))
		}
		count++
		if d := now.Sub(since).Seconds(); d >= 1 {
			shown, count, since = int(math.Round(float64(count)/d)), 0, now
		}
	}
}
