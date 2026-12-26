package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"
	"zattlebone/internal/term"

	"golang.org/x/crypto/ssh"
)

func startServer(t *testing.T, tweak ...func(*Options)) (*Server, string, context.CancelFunc) {
	path := filepath.Join(t.TempDir(), "sub", "key")
	key, err := LoadHostKey(path)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadHostKey(path)
	if err != nil || !bytes.Equal(key.PublicKey().Marshal(), again.PublicKey().Marshal()) {
		t.Fatal("host key was not kept")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	store, err := scores.Open(filepath.Join(filepath.Dir(path), "scores.json"))
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{FPS: 30, PerIP: 4, Rules: game.Rules{Mode: "ffa", CPU: "adaptive", Win: 10}}
	if len(tweak) > 0 {
		tweak[0](&opt)
	}
	s := New(key, opt, store, slog.New(slog.NewTextHandler(logs, nil)))
	testLogs.Store(s, logs)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Serve(ctx, l); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return s, l.Addr().String(), cancel
}

var pingPattern = regexp.MustCompile(`\x1b\[1;(\d+)H\x1b\[6n`)

// player is a fake terminal on the end of an SSH connection.
type player struct {
	conn   *ssh.Client
	in     io.Writer
	frames atomic.Int32
	wait   bool        // stay on the start screen
	mute   atomic.Bool // stop answering pings, like a stalled link
	mu     sync.Mutex
	out    bytes.Buffer
	seen   int
	sx, sy int
	cells  [40][120]rune
	closed chan struct{}
}

func join(t *testing.T, addr, name, command string) *player {
	t.Helper()
	return connect(t, addr, name, command, false)
}

func connect(t *testing.T, addr, name, command string, wait bool, auth ...ssh.AuthMethod) *player {
	t.Helper()
	if len(auth) > 0 { // as ssh does
		auth = append(auth, noKey())
	}
	conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: name, Auth: auth, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	sess, err := conn.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.RequestPty("xterm", 40, 120, nil); err != nil {
		t.Fatal(err)
	}
	p := &player{conn: conn, wait: wait, closed: make(chan struct{})}
	p.in, _ = sess.StdinPipe()
	out, _ := sess.StdoutPipe()
	if command == "" {
		err = sess.Shell()
	} else {
		err = sess.Start(command)
	}
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(p.closed)
		var tail []byte
		sized := false
		b := make([]byte, 65536)
		for {
			n, err := out.Read(b)
			if err != nil {
				return
			}
			p.mu.Lock()
			p.out.Write(b[:n])
			p.mu.Unlock()
			if bytes.Contains(b[:n], []byte("\x1b[c")) {
				io.WriteString(p.in, "\x1b[?6c")
			}
			if !sized && strings.Contains(p.text(), "\x1b[?2026l") {
				sized = true
				io.WriteString(p.in, "x") // past the welcome
			}
			tail = append(tail, b[:n]...)
			found := pingPattern.FindAllSubmatchIndex(tail, -1)
			var pongs strings.Builder
			for _, m := range found {
				fmt.Fprintf(&pongs, "\x1b[1;%sR", tail[m[2]:m[3]])
			}
			if pings := len(found); pings > 0 {
				tail = tail[found[pings-1][1]:]
			}
			tail = bytes.Clone(tail[max(0, len(tail)-32):])
			pings := len(found)
			if p.frames.Add(int32(pings)) == int32(pings) && pings > 0 && !p.wait {
				io.WriteString(p.in, " ") // press start
			}
			if !p.mute.Load() {
				io.WriteString(p.in, pongs.String())
			}
		}
	}()
	return p
}

func (p *player) text() string { p.mu.Lock(); defer p.mu.Unlock(); return p.out.String() }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never happened: " + what)
}

func names(s *Server) string {
	var n []string
	for _, t := range s.world.Snapshot().Tanks {
		n = append(n, t.Name)
	}
	slices.Sort(n)
	return strings.Join(n, " ")
}

func TestPlayersOverSSH(t *testing.T) {
	t.Parallel()
	s, addr, stop := startServer(t)
	want := func(w string) {
		t.Helper()
		eventually(t, w+", have "+names(s), func() bool { return names(s) == w })
	}
	want("")
	a := join(t, addr, "rook", "")
	want("CPU-1 CPU-2 ROOK")
	b := join(t, addr, "rook", "")
	want("CPU-1 ROOK ROOK-2")
	c := join(t, addr, "evil\x1b[2J name", "")
	want("EVIL2JNAME ROOK ROOK-2")
	d := join(t, addr, "fourth", "")
	want("EVIL2JNAME FOURTH ROOK ROOK-2")
	d.conn.Close() // dropped connection
	want("EVIL2JNAME ROOK ROOK-2")
	io.WriteString(c.in, "\x03")
	want("CPU-1 ROOK ROOK-2")
	<-c.closed
	if !strings.HasSuffix(c.text(), "Score: 0.\r\n") || !strings.Contains(c.text(), term.LeaveScreen) {
		t.Errorf("bad goodbye: %q", c.text()[max(0, len(c.text())-200):])
	}

	// Driving over the wire moves the right tank.
	at := func() (x, z float64) {
		for _, k := range s.world.Snapshot().Tanks {
			if k.Name == "ROOK" {
				return k.X, k.Z
			}
		}
		return
	}
	x, z := at()
	io.WriteString(a.in, "w")
	eventually(t, "ROOK drives", func() bool { nx, nz := at(); return game.Dist(x, z, nx, nz) > 2 })
	eventually(t, "frames", func() bool { return b.frames.Load() > 30 })

	stop() // server shutdown restores screens
	<-a.closed
	if !strings.Contains(a.text(), term.LeaveScreen) {
		t.Error("screen not restored at shutdown")
	}
}

func TestStalledTerminalGetsFewFrames(t *testing.T) {
	t.Parallel()
	_, addr, _ := startServer(t)
	p := join(t, addr, "slow", "")
	eventually(t, "frames", func() bool { return p.frames.Load() > 5 })
	p.mute.Store(true)
	time.Sleep(300 * time.Millisecond)
	n := p.frames.Load()
	time.Sleep(time.Second)
	if got := p.frames.Load() - n; got > maxInFlight {
		t.Errorf("sent %d frames to a terminal that stopped answering", got)
	}
	p.mute.Store(false)
	eventually(t, "recovery", func() bool { return p.frames.Load() > n+15 })
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	if p := join(t, addr, "x", "rm -rf /"); true {
		<-p.closed
		if !strings.Contains(p.text(), "Unknown command") {
			t.Error(p.text())
		}
	}
	conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "x", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Dial("tcp", addr); err == nil {
		t.Error("port forwarding was allowed")
	}
	closed := make(chan struct{})
	go func() { conn.Wait(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Error("connection survived a forwarding attempt")
	}
	conn, err = ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "x", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	sess, _ := conn.NewSession()
	if out, err := sess.CombinedOutput(""); err == nil || !strings.Contains(string(out), "add -t") {
		t.Errorf("no terminal: %q %v", out, err)
	}
	for range game.MaxPlayers {
		s.world.Join("bot")
	}
	p := join(t, addr, "late", "")
	eventually(t, "in line", func() bool { return strings.Contains(p.text(), "YOU ARE NUMBER 1 IN LINE") })
	if strings.Contains(names(s), "LATE") {
		t.Error("joined a full game")
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(b)
}

func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

var testLogs sync.Map

func TestConnectionLog(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	v, _ := testLogs.Load(s)
	logs := v.(*syncBuffer)
	has := func(parts ...string) {
		t.Helper()
		eventually(t, strings.Join(parts, " "), func() bool {
			for _, line := range strings.Split(logs.String(), "\n") {
				if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) }) {
					return true
				}
			}
			return false
		})
	}
	a := join(t, addr, "ann", "")
	has("msg=connected", "ip=127.0.0.1", "user=ann", "client=SSH-2.0-Go", "port=")
	has("msg=joined", "user=ann", "term=xterm", "name=ANN")
	has("start screen", "size=120x40")
	io.WriteString(a.in, "\x03")
	has("msg=left", "name=ANN", "reason=quit", "kills=0")
	a.conn.Close()
	has("msg=disconnected", "user=ann", "duration=")
	b := join(t, addr, "bob\nmsg=forged", "")
	has("msg=joined", `user="bob\nmsg=forged"`)
	b.conn.Close()
	has("msg=left", "reason=\"connection lost\"")
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
	c.Close()
	has("connection failed", "ip=127.0.0.1")
}

func TestStartScreen(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := connect(t, addr, "ann", "", true)
	eventually(t, "title frames", func() bool { return p.frames.Load() > 5 })
	if names(s) != "" || !strings.Contains(p.text(), "PRESS SPACE TO START") {
		t.Fatalf("joined without pressing start: %q", names(s))
	}
	io.WriteString(p.in, " ")
	eventually(t, "joined", func() bool { return names(s) == "ANN CPU-1 CPU-2" })
}

func TestAddressLimitAndIdle(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t, func(o *Options) { o.PerIP, o.Idle = 1, time.Second })
	a := join(t, addr, "ann", "")
	eventually(t, "joined", func() bool { return strings.Contains(names(s), "ANN") })
	b := join(t, addr, "bob", "")
	<-b.closed
	if !strings.Contains(b.text(), "Only 1 players") {
		t.Errorf("%q", b.text())
	}
	<-a.closed
	if !strings.Contains(a.text(), "away too long") {
		t.Error("idle player was not told why")
	}
	eventually(t, "empty", func() bool { return names(s) == "" })
}

// publicListener makes connections look as if they come from the internet.
type publicListener struct{ net.Listener }
type publicConn struct{ net.Conn }

func (l publicListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return publicConn{c}, nil
}

func (publicConn) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 9} }

func startPublic(t *testing.T) (*Server, string) {
	s, _, _ := startServer(t, func(o *Options) { o.waits.hello = 2 * time.Second }) // for its settings; served again below
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pub := publicListener{l}
		for {
			c, err := pub.Accept()
			if err != nil {
				return
			}
			go s.handle(ctx, c)
		}
	}()
	t.Cleanup(func() { cancel(); l.Close(); <-done })
	return s, l.Addr().String()
}

// Reading the "are you sure" question slowly, or answering no, is no attack.
func TestSlowFirstVisit(t *testing.T) {
	t.Parallel()
	s, addr := startPublic(t)
	var wg sync.WaitGroup
	for i := range strikeLimit + 1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "ann", HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error {
				if i > 0 {
					return errors.New("no")
				}
				time.Sleep(s.opt.waits.hello + time.Second)
				return nil
			}})
			if i == 0 {
				if err != nil {
					t.Error("dropped while reading the question:", err)
				} else {
					conn.Close()
				}
			}
		}()
	}
	wg.Wait()
	if s.guard.Blocked("203.0.113.7", time.Now()) {
		t.Error("blocked for answering no")
	}
}

func TestScannersAreBlocked(t *testing.T) {
	t.Parallel()
	s, addr := startPublic(t)
	for range strikeLimit {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
		io.Copy(io.Discard, c)
		c.Close()
	}
	eventually(t, "blocked", func() bool { return s.guard.Blocked("203.0.113.7", time.Now()) })
}

// A stray word or a missing -t must not lead to a block; commands must.
func TestHonestMistakes(t *testing.T) {
	t.Parallel()
	s, addr := startPublic(t)
	try := func(command string) {
		conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "ann", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		sess, err := conn.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		sess.CombinedOutput(command)
	}
	for range strikeLimit + 1 {
		try("brail")
		try("pictures")
	}
	if s.guard.Blocked("203.0.113.7", time.Now()) {
		t.Fatal("blocked for a typo")
	}
	for range strikeLimit {
		try("cat /proc/cpuinfo")
	}
	eventually(t, "blocked", func() bool { return s.guard.Blocked("203.0.113.7", time.Now()) })
}

// A terminal that stops reading loses its tank, and keeps its score.
func TestStuckReader(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t, func(o *Options) { o.waits.write = 3 * time.Second })
	conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "stuck", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, reqs, err := conn.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(reqs)
	pty := struct {
		Term             string
		Cols, Rows, W, H uint32
		Modes            string
	}{"foot", maxCols, maxRows, 0, 0, ""}
	ch.SendRequest("pty-req", true, ssh.Marshal(pty))
	ch.SendRequest("shell", true, nil)
	io.WriteString(ch, "\x1b[?62c")
	time.Sleep(200 * time.Millisecond)
	io.WriteString(ch, "x") // past the welcome
	time.Sleep(200 * time.Millisecond)
	io.WriteString(ch, " ")
	eventually(t, "joined", func() bool { return strings.Contains(names(s), "STUCK") })
	stop := make(chan struct{})
	defer close(stop)
	go func() { // answer pings without ever reading, to fill the window
		// Which frames were sent is unknown, so this answers for all of them:
		// one reply covers earlier frames, and at least four may be waiting.
		// The tank keeps turning, as standing still takes little data.
		var all strings.Builder
		for i := 4; i <= 200; i += 4 {
			fmt.Fprintf(&all, "\x1b[1;%dR", i)
		}
		all.WriteString("a")
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond): // just within inputRate
				io.WriteString(ch, all.String())
			}
		}
	}()
	for range 45 {
		if names(s) == "" {
			return
		}
		time.Sleep(time.Second)
	}
	t.Error("the tank is still there")
}

func TestAbilityKey(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := join(t, addr, "ann", "")
	eventually(t, "joined", func() bool { return strings.Contains(names(s), "ANN") })
	io.WriteString(p.in, "e")
	eventually(t, "ability", func() bool {
		for _, k := range s.world.Snapshot().Tanks {
			if k.Name == "ANN" && k.Cool > 0 {
				return true
			}
		}
		return false
	})
	io.WriteString(p.in, "\x03")
}

func TestConnectionEndsWithGame(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := join(t, addr, "ann", "")
	eventually(t, "joined", func() bool { return strings.Contains(names(s), "ANN") })
	io.WriteString(p.in, "\x03")
	eventually(t, "connection closed", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.total == 0 && len(s.perIP) == 0 })
}

// In terminals with plain keyboards, Alt sends an escape byte first.
func TestAwkwardKeys(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	for name, typed := range map[string][]string{
		"altp": {"\x1bP", "\x03"}, "altbracket": {"\x1b]", "\x03"}, "esc": {"\x1b", "\x1b"},
	} {
		p := join(t, addr, name, "")
		up := strings.ToUpper(name)
		eventually(t, "joined", func() bool { return strings.Contains(names(s), up) })
		for _, k := range typed {
			io.WriteString(p.in, k)
			time.Sleep(300 * time.Millisecond)
		}
		eventually(t, name+" quits", func() bool { return !strings.Contains(names(s), up) })
	}
	p := join(t, addr, "alive", "")
	eventually(t, "joined", func() bool { return strings.Contains(names(s), "ALIVE") })
	io.WriteString(p.in, "\x1bP")
	time.Sleep(400 * time.Millisecond)
	n := p.frames.Load()
	time.Sleep(time.Second)
	if got := p.frames.Load() - n; got < 15 {
		t.Errorf("only %d frames in the second after Alt+Shift+P", got)
	}
}

func TestIPv6Neighbourhood(t *testing.T) {
	s, _, _ := startServer(t)
	n := 0
	for i := range 100 {
		if _, polite, _ := s.admit(ipGroup(fmt.Sprintf("2001:db8:1:%x::1", i))); polite {
			n++
		}
	}
	if n != 18 {
		t.Errorf("one /48 got %d connections", n)
	}
	if _, polite, _ := s.admit(ipGroup("2001:db8:2::1")); !polite {
		t.Error("a neighbour was refused")
	}
}

// A session that is closed without playing must not hold a place.
func TestClosedSessionFreesItsPlace(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "x", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, reqs, err := conn.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(reqs)
	ch.Close()
	eventually(t, "place freed", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.total == 0 })
}

// One Esc may be a slip, or a key cut in two by the network.
func TestOneEscapeDoesNotQuit(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := join(t, addr, "ann", "")
	eventually(t, "joined", has(s, "ANN"))
	io.WriteString(p.in, "\x1b")
	time.Sleep(600 * time.Millisecond)
	if !has(s, "ANN")() {
		t.Fatal("quit at once")
	}
	io.WriteString(p.in, "qc") // Q does nothing, and C chooses the next tank
	eventually(t, "choice", func() bool {
		for _, k := range s.world.Snapshot().Tanks {
			if k.Name == "ANN" && k.Changing {
				return true
			}
		}
		return false
	})
	io.WriteString(p.in, "\x1b")
	eventually(t, "quits", func() bool { return !has(s, "ANN")() })
}

// Esc closes a list, and does not count towards quitting.
func TestEscapeClosesLists(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := join(t, addr, "ann", "")
	eventually(t, "joined", has(s, "ANN"))
	for range 2 {
		io.WriteString(p.in, "\t\t\t\t")
		eventually(t, "the list", func() bool { return strings.Contains(p.screen(), "CHOOSE NEXT TANK") })
		io.WriteString(p.in, "\x1b")
		eventually(t, "closed", func() bool { return !strings.Contains(p.screen(), "CHOOSE NEXT TANK") })
	}
	if !has(s, "ANN")() {
		t.Error("quit")
	}
}

func TestAdminsFileIsReadAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admins")
	a, b := newKey(t).PublicKey(), newKey(t).PublicKey()
	s := &Server{opt: Options{Admins: path}, log: slog.New(slog.DiscardHandler)}
	is := func(k ssh.PublicKey) bool { return s.isAdmin(ssh.FingerprintSHA256(k)) }
	if is(a) {
		t.Error("admin without a file")
	}
	os.WriteFile(path, ssh.MarshalAuthorizedKey(a), 0o600)
	if !is(a) || is(b) || !is(a) {
		t.Error("wrong admins")
	}
	os.WriteFile(path, append(ssh.MarshalAuthorizedKey(a), ssh.MarshalAuthorizedKey(b)...), 0o600)
	if !is(b) {
		t.Error("the change was missed")
	}
	os.Remove(path)
	if is(a) {
		t.Error("admin after the file is gone")
	}
}

func TestControlsOnStartScreen(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t)
	p := connect(t, addr, "ann", "", true)
	eventually(t, "start screen", func() bool { return strings.Contains(p.screen(), "TAB CONTROLS") })
	io.WriteString(p.in, "\t")
	eventually(t, "controls", func() bool { return strings.Contains(p.screen(), "CHOOSE NEXT TANK") })
	io.WriteString(p.in, "\t")
	eventually(t, "closed", func() bool { return !strings.Contains(p.screen(), "CHOOSE NEXT TANK") })
	io.WriteString(p.in, "\t ")
	eventually(t, "joined", has(s, "ANN"))
	eventually(t, "the battlefield", func() bool {
		return strings.Contains(p.screen(), "CONNECTED") && !strings.Contains(p.screen(), "CHOOSE NEXT TANK")
	})
}

func TestTerminalSizeLimit(t *testing.T) {
	for in, want := range map[[2]uint32]Size{
		{157, 47}:            {157, 47},
		{640, 200}:           {maxCols, maxRows},
		{640, 50}:            {maxCols, 50},
		{1 << 31, 1<<32 - 1}: {maxCols, maxRows},
	} {
		if got := *clampSize(in[0], in[1]); got != want {
			t.Errorf("%v became %v", in, got)
		}
	}
}
