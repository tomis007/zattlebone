package server

import (
	"crypto/ed25519"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"zattlebone/internal/game"

	"golang.org/x/crypto/ssh"
)

func newKey(t *testing.T) ssh.Signer {
	_, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func noKey() ssh.AuthMethod {
	return ssh.KeyboardInteractive(func(string, string, []string, []bool) ([]string, error) { return nil, nil })
}

func withAdmin(t *testing.T) (*Server, string, ssh.Signer) {
	boss := newKey(t)
	file := filepath.Join(t.TempDir(), "admins")
	text := "# people in charge\n\n" + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(boss.PublicKey()))) + " boss@example\n"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	s, addr, _ := startServer(t, func(o *Options) { o.Keys, o.Admins, o.PerIP = true, file, 0 })
	return s, addr, boss
}

var output = regexp.MustCompile(`\x1b\[([0-9;?>]*)([A-Za-z])|\x1b[_P][^\x1b]*\x1b\\|\x1b\][^\a]*\a|.`)

// screen is what the player's terminal shows now; output holds only changes.
func (p *player) screen() string {
	p.mu.Lock()
	raw := p.out.String()[p.seen:]
	for len(raw) > 0 && raw[len(raw)-1] >= 0x80 {
		if r, n := utf8.DecodeLastRuneInString(raw); r != utf8.RuneError || n != 1 {
			break
		}
		raw = raw[:len(raw)-1]
	}
	used := len(raw)
	for _, idx := range output.FindAllStringSubmatchIndex(raw, -1) {
		if idx[1]-idx[0] == 1 && raw[idx[0]] == '\x1b' { // incomplete escape at the end
			used = idx[0]
			break
		}
		m0, m1, m2 := raw[idx[0]:idx[1]], "", ""
		if idx[2] >= 0 {
			m1 = raw[idx[2]:idx[3]]
		}
		if idx[4] >= 0 {
			m2 = raw[idx[4]:idx[5]]
		}
		switch {
		case m2 == "J":
			p.cells = [40][120]rune{}
		case m2 == "H":
			p.sx, p.sy = 0, 0
			fmt.Sscanf(m1, "%d;%d", &p.sy, &p.sx)
			p.sx, p.sy = max(0, p.sx-1), max(0, p.sy-1)
		case m2 == "" && !strings.HasPrefix(m0, "\x1b") && p.sx < 120 && p.sy < 40:
			p.cells[p.sy][p.sx], _ = utf8.DecodeRuneInString(m0)
			p.sx++
		}
	}
	p.seen += used
	cells := p.cells
	p.mu.Unlock()
	var b strings.Builder
	for _, row := range cells {
		for _, c := range row {
			b.WriteRune(max(c, ' '))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func has(s *Server, name string) func() bool {
	return func() bool { return strings.Contains(" "+names(s)+" ", " "+name+" ") }
}

// Records follow the key, whatever the name; without one nothing is kept.
func TestRecordsFollowKeys(t *testing.T) {
	t.Parallel()
	s, addr, _ := withAdmin(t)
	k := newKey(t)
	for _, name := range []string{"ann", "annie"} {
		p := connect(t, addr, name, "", false, ssh.PublicKeys(k))
		eventually(t, "joined", has(s, strings.ToUpper(name)))
		io.WriteString(p.in, " ")
		eventually(t, "shot", func() bool {
			for _, x := range s.world.Snapshot().Tanks {
				if !x.CPU && x.Shots > 0 {
					return true
				}
			}
			io.WriteString(p.in, " ")
			return false
		})
		io.WriteString(p.in, "\x03")
		<-p.closed
	}
	eventually(t, "two rounds", func() bool {
		r := s.store.Record(ssh.FingerprintSHA256(k.PublicKey()))
		return r.Rounds == 2 && r.Name == "ANNIE" && r.Shots >= 2
	})
	p := connect(t, addr, "ann", "", true, ssh.PublicKeys(k))
	eventually(t, "welcome", func() bool { return strings.Contains(p.screen(), "WELCOME BACK") })
	q := connect(t, addr, "ann", "", false, noKey())
	eventually(t, "joined without a key", has(s, "ANN"))
	io.WriteString(q.in, "\t\t\t")
	eventually(t, "hint", func() bool { return strings.Contains(q.screen(), "MAKE AN SSH KEY") })
}

func TestAdminCommands(t *testing.T) {
	t.Parallel()
	s, addr, boss := withAdmin(t)
	ann := connect(t, addr, "ann", "", false, ssh.PublicKeys(newKey(t)))
	bob := connect(t, addr, "bob", "", false, noKey())
	b := connect(t, addr, "boss", "", false, ssh.PublicKeys(boss))
	for _, n := range []string{"ANN", "BOB", "BOSS"} {
		eventually(t, n, has(s, n))
	}
	// Players' slashes do nothing.
	io.WriteString(ann.in, "/mode hill")
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(ann.screen(), "ADMIN ") || s.world.Snapshot().Rules.Mode != "ffa" {
		t.Fatal("a player got an admin prompt")
	}
	eventually(t, "ann is still here", has(s, "ANN"))

	io.WriteString(b.in, "/")
	eventually(t, "all commands", func() bool {
		return strings.Contains(b.screen(), "kick NAME") && strings.Contains(b.screen(), "stop [SECONDS]")
	})
	io.WriteString(b.in, "mode c")
	eventually(t, "only what fits", func() bool {
		x := b.screen()
		return strings.Contains(x, "capture the flag") && strings.Contains(x, "> mode c") && !strings.Contains(x, "kick NAME") && !strings.Contains(x, "hold the circle")
	})
	io.WriteString(b.in, "t\t\r")
	eventually(t, "capture the flag", func() bool { r := s.world.Snapshot().Rules; return r.Mode == "ctf" && r.Win == 3 })
	io.WriteString(b.in, "/arena city\r")
	eventually(t, "city", func() bool { return s.world.Snapshot().Arena == "City" })
	io.WriteString(b.in, "/say Hello all\r")
	eventually(t, "answered in the panel", func() bool { return strings.Contains(b.screen(), "said") })
	eventually(t, "said", func() bool { return strings.Contains(bob.screen(), "HELLO ALL") })
	io.WriteString(b.in, "/kick bob\r")
	<-bob.closed
	if !strings.Contains(bob.text(), "removed you") {
		t.Error("bob was not told")
	}
	// While typing, letters are only letters, and Esc only cancels.
	io.WriteString(b.in, "/q")
	time.Sleep(100 * time.Millisecond)
	io.WriteString(b.in, "\x1b")
	time.Sleep(400 * time.Millisecond)
	if !has(s, "BOSS")() {
		t.Error("typing q quit the game")
	}
	eventually(t, "panel closed", func() bool { return !strings.Contains(b.screen(), "ADMIN ") })
	run := func(auth ssh.AuthMethod, command string) string {
		p := connect(t, addr, "ops", command, true, auth)
		<-p.closed
		return p.text()
	}
	if out := run(ssh.PublicKeys(boss), "admin who"); !strings.Contains(strings.Join(strings.Fields(out), " "), "ANN 127.0.0.1") || !strings.Contains(out, "BOSS") {
		t.Errorf("who: %q", out)
	}
	if out := run(ssh.PublicKeys(newKey(t)), "admin next"); !strings.Contains(out, "not in the admins file") {
		t.Errorf("a stranger's command: %q", out)
	}
	for in, want := range map[string]string{"mode chess": "unknown mode", "arena moon": "unknown arena", "cpu genius": "unknown CPU skill",
		"kick nobody": "nobody here", "ban ann x": "minutes", "stop x": "seconds", "mode": "unknown mode", "dance": "unknown command", "": "say TEXT", "help": "stop [SECONDS]"} {
		if out := s.admin(&guest{}, in); !strings.Contains(out, want) {
			t.Errorf("%q answered %q", in, out)
		}
	}
	if m := s.world.Snapshot(); m.Rules.Mode != "ctf" || m.Arena != "City" {
		t.Error("a bad command changed the game")
	}
}

func TestBan(t *testing.T) {
	t.Parallel()
	s, addr, boss := withAdmin(t)
	bad := newKey(t)
	p := connect(t, addr, "pest", "", false, ssh.PublicKeys(bad))
	b := connect(t, addr, "boss", "", false, ssh.PublicKeys(boss))
	eventually(t, "joined", func() bool { return has(s, "PEST")() && has(s, "BOSS")() })
	io.WriteString(b.in, "/ban boss\r/ban pest 5\r")
	<-p.closed
	if !strings.Contains(p.text(), "banned you") || !has(s, "BOSS")() {
		t.Error("wrong one banned, or not told")
	}
	again := connect(t, addr, "other", "", true, ssh.PublicKeys(bad))
	<-again.closed
	if !strings.Contains(again.text(), "You are banned") {
		t.Errorf("got back in: %q", again.text())
	}
	// Someone elsewhere is refused by address too.
	far := &guest{group: "203.0.113.7", name: "FAR", playing: true, disconnect: func(error) {}}
	s.enter(far)
	gone := 0
	for range 2 { // their other connections, one of them on the start screen
		s.enter(&guest{group: "203.0.113.7", name: "FAR-2", playing: gone == 0, disconnect: func(error) { gone++ }})
	}
	s.enter(&guest{group: "203.0.113.8", name: "NEAR", playing: true, disconnect: func(error) { t.Error("someone else was removed") }})
	s.admin(&guest{group: "127.0.0.1"}, "ban far")
	if gone != 2 {
		t.Errorf("%d of 2 other connections removed", gone)
	}
	if !s.guard.Blocked("203.0.113.7", time.Now()) {
		t.Error("address not blocked")
	}
	s.admin(&guest{}, "unban")
	if s.guard.Blocked("203.0.113.7", time.Now()) || s.banned(ssh.FingerprintSHA256(bad.PublicKey())) {
		t.Error("unban did nothing")
	}
}

func TestStopCountdown(t *testing.T) {
	t.Parallel()
	s, addr, _ := withAdmin(t)
	p := connect(t, addr, "ann", "", false, noKey())
	eventually(t, "joined", has(s, "ANN"))
	s.admin(&guest{}, "stop 1")
	s.admin(&guest{}, "stop off")
	time.Sleep(1500 * time.Millisecond)
	if !has(s, "ANN")() {
		t.Fatal("stopped although called off")
	}
	s.admin(&guest{}, "stop 2")
	s.admin(&guest{}, "stop 2x") // a slip must not call it off
	eventually(t, "warning", func() bool { return strings.Contains(p.screen(), "SERVER STOPS IN 2") })
	<-p.closed
}

// A tank destroyed by another sees the replay, and Space ends it.
func TestReplayOverSSH(t *testing.T) {
	t.Parallel()
	s, addr, _ := startServer(t, func(o *Options) { o.Rules = game.Rules{Mode: "ffa", CPU: "hard"} })
	p := join(t, addr, "ann", "")
	eventually(t, "joined", has(s, "ANN"))
	dead := func() bool {
		for _, k := range s.world.Snapshot().Tanks {
			if k.Name == "ANN" {
				return k.Dead > 0
			}
		}
		return false
	}
	for range 60 {
		// Hurry on to when a tank gets them, which is up to chance.
		for i := 0; i < 20000 && !dead(); i++ {
			s.world.Step(1. / 30)
		}
		for range 100 {
			if strings.Contains(p.screen(), "REPLAY: SEEN BY CPU") {
				return
			}
			if !dead() {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	t.Error("no replay")
}

// The start screen steps through the tanks, and remembers the last one driven.
func TestChooseTank(t *testing.T) {
	t.Parallel()
	s, addr, _ := withAdmin(t)
	k := newKey(t)
	p := connect(t, addr, "ann", "", true, ssh.PublicKeys(k))
	eventually(t, "standard first", func() bool { return strings.Contains(p.screen(), "<  STANDARD  >") })
	io.WriteString(p.in, "d\x1b[C") // a letter and an arrow
	eventually(t, "lancer", func() bool { return strings.Contains(p.screen(), "<  LANCER  >") })
	io.WriteString(p.in, "dd")
	eventually(t, "round to standard", func() bool { return strings.Contains(p.screen(), "<  STANDARD  >") })
	io.WriteString(p.in, "a ")
	eventually(t, "joined", has(s, "ANN"))
	used := map[game.Class]bool{}
	for _, x := range s.world.Snapshot().Tanks {
		if !x.CPU && x.Class != game.Scout {
			t.Error("joined with", x.Class)
		} else if x.CPU {
			used[x.Class] = true
		}
	}
	if len(used) != 2 {
		t.Error("two CPUs share a tank")
	}
	eventually(t, "shot", func() bool {
		io.WriteString(p.in, " ")
		for _, x := range s.world.Snapshot().Tanks {
			if !x.CPU && x.Shots > 0 {
				return true
			}
		}
		return false
	})
	io.WriteString(p.in, "\x03")
	<-p.closed
	again := connect(t, addr, "ann", "", true, ssh.PublicKeys(k))
	eventually(t, "scout again", func() bool { return strings.Contains(again.screen(), "<  SCOUT  >") })
}

func TestHints(t *testing.T) {
	s := &Server{guests: map[*guest]bool{{name: "ANN", playing: true}: true, {name: "ANTON", playing: true}: true, {name: "waiting"}: true}}
	for line, want := range map[string]string{"": "", "w": "who", "k": "kick ", "s": "s", "un": "unban", "kick a": "kick AN", "ban ant": "ban ANTON",
		"mode h": "mode hill", "MODE T": "mode teams", "arena r": "arena ring", "ban ann 5": "ban ann 5", "say h": "say h", "zzz": "zzz", "zzz a": "zzz a"} {
		if _, got := s.hints(line); got != want {
			t.Errorf("%q completes to %q, want %q", line, got, want)
		}
	}
	if fits, _ := s.hints("kick "); len(fits) != 4 {
		t.Error("kick offers", fits)
	}
	c := &console{server: s, open: true}
	for cols := 1; cols < 100; cols += 7 { // any size must do
		for rows := 1; rows < 60; rows++ {
			for _, c.line = range []string{"", "kick ", strings.Repeat("x", 80)} {
				if n := c.panelRows(rows); n > 0 {
					c.draw(1, n, cols)
				}
			}
			c.answer = strings.Split(adminHelp(), "\n")
			if n := c.panelRows(rows); n > 0 {
				c.draw(1, n, cols)
			}
			c.answer = nil
		}
	}
}

// Each name in the list must mean one person.
func TestSameNames(t *testing.T) {
	s := &Server{guests: map[*guest]bool{}, bans: map[string]time.Time{}, guard: NewGuard(), log: slog.New(slog.DiscardHandler)}
	gone := map[*guest]bool{}
	in := func(name, group string) *guest {
		g := &guest{name: name, group: group}
		g.disconnect = func(error) { gone[g] = true }
		s.enter(g)
		return g
	}
	a, b, c := in("root", "203.0.113.1"), in("ROOT", "203.0.113.2"), in("two words", "203.0.113.3")
	d := in("", "203.0.113.4")
	if a.name != "root" || b.name != "ROOT-2" || c.name != "two_words" || d.name != "unnamed" {
		t.Fatal(a.name, b.name, c.name, d.name)
	}
	s.named(b, "ROOT") // starts to play under the other's name
	if b.name != "ROOT" || a.name != "root-2" {
		t.Fatal(a.name, b.name)
	}
	boss := &guest{group: "127.0.0.1"}
	s.admin(boss, "ban root-2")
	s.admin(boss, "kick two_words")
	if !gone[a] || gone[b] || !gone[c] || gone[d] || s.guard.Blocked(b.group, time.Now()) {
		t.Error("the wrong people were removed", gone)
	}
}

// Taking someone out of the admins file counts at once.
func TestFormerAdmin(t *testing.T) {
	t.Parallel()
	s, addr, boss := withAdmin(t)
	b := connect(t, addr, "boss", "", false, ssh.PublicKeys(boss))
	eventually(t, "joined", has(s, "BOSS"))
	io.WriteString(b.in, "/")
	eventually(t, "panel", func() bool { return strings.Contains(b.screen(), "ADMIN ") })
	if err := os.WriteFile(s.opt.Admins, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	io.WriteString(b.in, "mode ctf\r")
	eventually(t, "panel closed", func() bool { return !strings.Contains(b.screen(), "ADMIN ") })
	io.WriteString(b.in, "/")
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(b.screen(), "ADMIN ") || s.world.Snapshot().Rules.Mode != "ffa" {
		t.Error("still an admin")
	}
}
