package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"

	"golang.org/x/crypto/ssh"
)

func TestLineup(t *testing.T) {
	playing := 2
	l := newLineup(2, func() int { return playing })
	enter := func() bool { playing++; return true }
	a, b, c := &guest{}, &guest{}, &guest{}
	if l.join(a, enter) || !l.look(a).full {
		t.Fatal("joined a full game")
	}
	l.wait(a)
	l.wait(b)
	l.wait(a) // changes nothing
	if s := l.look(b); s.place != 2 || !slices.Equal(s.line, []*guest{a, b}) {
		t.Fatalf("%+v", s)
	}
	playing--
	if l.join(c, enter) || l.join(b, enter) {
		t.Fatal("someone jumped the line")
	}
	if s := l.look(a); !s.kept || s.place != 0 || l.look(b).place != 1 {
		t.Fatalf("%+v", s)
	}
	l.leave(a) // so the place goes to the next
	if !l.look(b).kept || !l.join(b, enter) || playing != 2 {
		t.Fatal("the next in line did not get in")
	}
	playing--
	if l.look(c).full || !l.join(c, enter) || playing != 2 {
		t.Fatal("a free place was not given")
	}
}

// Those in line get in one after the other, and lose their turn if they are away.
func TestLineOverSSH(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t, func(o *Options) { o.PerIP, o.waits.turn = 0, time.Second })
	var ids []int
	for range game.MaxPlayers {
		id, _, _ := s.world.Join("bot")
		ids = append(ids, id)
	}
	has := func(p *player, text string) {
		t.Helper()
		eventually(t, text, func() bool { return strings.Contains(p.text(), text) })
	}
	a := connect(t, addr, "ann", "", true)
	has(a, "PLAYERS ONLINE 8 OF 8")
	has(a, "NUMBER 1 IN LINE")
	b := connect(t, addr, "bob", "", true)
	has(b, "NUMBER 2 IN LINE")
	s.world.Leave(ids[0])
	has(a, "YOUR TURN! PRESS SPACE")
	<-a.closed
	if !strings.Contains(a.text(), "did not start in time") {
		t.Error("was not told about the missed turn")
	}
	has(b, "YOUR TURN! PRESS SPACE")
	io.WriteString(b.in, " ")
	eventually(t, "bob plays", func() bool { return strings.Contains(names(s), "BOB") })
	if n := s.world.Online(); n != game.MaxPlayers {
		t.Errorf("%d players", n)
	}
}

// Someone choosing a tank while the game fills up gets in line instead.
func TestFullWhileChoosing(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := connect(t, addr, "ann", "", true)
	eventually(t, "start screen", func() bool { return strings.Contains(p.text(), "PRESS SPACE TO START") })
	for range game.MaxPlayers {
		s.world.Join("bot")
	}
	io.WriteString(p.in, " ")
	eventually(t, "in line", func() bool { return strings.Contains(p.text(), "NUMBER 1 IN LINE") })
}

// Players are warned halfway, and any key keeps them in the game.
func TestIdleWarning(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t, func(o *Options) { o.Idle = 2 * time.Second })
	p := join(t, addr, "ann", "")
	warned := func() int { return strings.Count(p.text(), "THERE?") } // spaces may not be sent
	eventually(t, "joined", func() bool { return strings.Contains(names(s), "ANN") })
	joined := time.Now()
	eventually(t, "warning", func() bool { return warned() > 0 })
	if d := time.Since(joined); d < 700*time.Millisecond {
		t.Errorf("warned after %v", d)
	}
	io.WriteString(p.in, "b")
	time.Sleep(1500 * time.Millisecond) // past the first deadline
	if !strings.Contains(names(s), "ANN") {
		t.Error("removed in spite of a key")
	}
	<-p.closed
	if !strings.Contains(p.text(), "away too long") {
		t.Error("was not told why")
	}
}

func fill(s *Server) (ids []int) {
	for range game.MaxPlayers {
		id, _, _ := s.world.Join("bot")
		ids = append(ids, id)
	}
	return ids
}

// Nobody waits for people who are away: they are warned, and leave the line.
func TestAwayInLine(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t, func(o *Options) { o.waits.start = 2 * time.Second })
	fill(s)
	a, b := connect(t, addr, "ann", "", true), connect(t, addr, "bob", "", true)
	in := func(n int) func() bool { return func() bool { return len(s.line.look(nil).line) == n } }
	eventually(t, "both in line", in(2))
	for range 30 {
		io.WriteString(b.in, "x")
		time.Sleep(100 * time.Millisecond)
	}
	<-a.closed
	if !strings.Contains(a.text(), "THERE?") || !strings.Contains(a.text(), "away too long") {
		t.Error("was not warned and told why")
	}
	if !in(1)() {
		t.Error("someone who pressed keys lost their place")
	}
}

// The line shows the names that admins can use.
func TestNamesInLine(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	ids := fill(s)
	a := connect(t, addr, "ann", "", true)
	eventually(t, "one in line", func() bool { return len(s.line.look(nil).line) == 1 })
	b := connect(t, addr, "ann", "", true)
	eventually(t, "two in line", func() bool { return len(s.line.look(nil).line) == 2 })
	if who := s.who(); !strings.Contains(who, "number 2 in line") {
		t.Error(who)
	}
	s.world.Leave(ids[0])
	eventually(t, "a turn", func() bool { return strings.Contains(a.text(), "YOUR TURN!") })
	io.WriteString(a.in, " ")
	eventually(t, "joined", has(s, "ANN"))
	s.mu.Lock()
	var waiting string
	for g := range s.guests {
		if !g.playing {
			waiting = strings.ToUpper(g.name)
		}
	}
	s.mu.Unlock()
	if waiting == "ANN" {
		t.Fatal("two people have one name")
	}
	eventually(t, "the name "+waiting, func() bool { return strings.Contains(b.screen(), "NEXT IN: "+waiting) })
}

// One Esc may be a slip, and costs nobody their place.
func TestEscapeInLine(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	fill(s)
	p := connect(t, addr, "ann", "", true)
	in := func() bool { return len(s.line.look(nil).line) == 1 }
	eventually(t, "in line", in)
	io.WriteString(p.in, "\x1b")
	eventually(t, "the question", func() bool { return strings.Contains(p.screen(), "PRESS ESC AGAIN") })
	if !in() {
		t.Fatal("left at once")
	}
	io.WriteString(p.in, "\x1b")
	<-p.closed
}

// Small windows do not get in, or in line, until they are enlarged.
func TestSmallWindow(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	for _, size := range [][2]int{{79, 24}, {80, 23}} {
		conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "ann", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		sess, err := conn.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		out := &syncBuffer{}
		sess.Stdout = out
		in, _ := sess.StdinPipe()
		sess.RequestPty("xterm", size[1], size[0], nil)
		sess.Shell()
		io.WriteString(in, "\x1b[?6c")
		eventually(t, "the reason", func() bool { return strings.Contains(out.String(), "MAKE IT AT LEAST 80 X 24") })
		for range 4 {
			io.WriteString(in, " ")
			time.Sleep(50 * time.Millisecond)
		}
		if names(s) != "" {
			t.Fatalf("%v got in", size)
		}
		ids := fill(s)
		io.WriteString(in, "  ")
		time.Sleep(200 * time.Millisecond)
		if len(s.line.look(nil).line) > 0 {
			t.Fatalf("%v got in line", size)
		}
		for _, id := range ids {
			s.world.Leave(id)
		}
		sess.WindowChange(24, 80)
		time.Sleep(100 * time.Millisecond)
		io.WriteString(in, "x")
		time.Sleep(100 * time.Millisecond)
		sess.WindowChange(size[1], size[0]) // too small again, on the start screen
		time.Sleep(100 * time.Millisecond)
		io.WriteString(in, " ")
		time.Sleep(100 * time.Millisecond)
		if names(s) != "" {
			t.Fatalf("%v got in from the start screen", size)
		}
		sess.WindowChange(24, 80)
		time.Sleep(100 * time.Millisecond)
		io.WriteString(in, " ")
		eventually(t, "joined", has(s, "ANN"))
		io.WriteString(in, "\x03")
		eventually(t, "left", func() bool { return !has(s, "ANN")() })
	}
}

// stuck is a terminal whose link can stall.
type stuck struct {
	io.Reader
	in io.Writer // for its answers, without which few frames come
	mu sync.Mutex
}

func (c *stuck) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range pingPattern.FindAllStringSubmatch(string(b), -1) {
		go fmt.Fprintf(c.in, "\x1b[1;%sR", m[1])
	}
	return len(b), nil
}

// A key that came in time counts, even if the game was busy past the deadline.
func TestKeyDuringStall(t *testing.T) {
	t.Parallel()
	var all sync.WaitGroup
	for range 12 {
		all.Add(1)
		go func() {
			defer all.Done()
			w := game.NewWorld()
			id, _, _ := w.Join("ann")
			r, in := io.Pipe()
			defer in.Close()
			conn, ticks := &stuck{Reader: r, in: in}, make(chan struct{}, 1)
			size := &atomic.Pointer[Size]{}
			size.Store(&Size{80, 24})
			s := &Session{conn: conn, size: size, ticks: ticks, world: w, id: id, name: "ANN", fps: 30, idle: 600 * time.Millisecond, store: &scores.Store{},
				patience: time.Minute, turn: time.Minute, gone: func() {}, look: func() spot { return spot{} }}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				for ctx.Err() == nil {
					select {
					case ticks <- struct{}{}:
					default:
					}
					time.Sleep(10 * time.Millisecond)
				}
			}()
			done := make(chan error, 1)
			go func() { done <- s.Run(ctx) }()
			io.WriteString(in, "\x1b[?6c")
			time.Sleep(300 * time.Millisecond)
			conn.mu.Lock()
			time.Sleep(100 * time.Millisecond)
			io.WriteString(in, "\x1b[I")
			io.WriteString(in, "x")
			time.Sleep(350 * time.Millisecond)
			conn.mu.Unlock()
			select {
			case err := <-done:
				t.Errorf("removed in spite of a key: %v", err)
				return
			case <-time.After(100 * time.Millisecond):
			}
			if err := <-done; !errors.Is(err, errIdle) {
				t.Errorf("ended with %v", err)
			}
		}()
	}
	all.Wait()
}
