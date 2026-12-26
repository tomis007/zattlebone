package server

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"

	"golang.org/x/crypto/ssh"
)

func TestOnlyInvitedPlayers(t *testing.T) {
	t.Parallel()
	ann, boss, stranger := newKey(t), newKey(t), newKey(t)
	dir := t.TempDir()
	list := func(name string, k ssh.Signer) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, ssh.MarshalAuthorizedKey(k.PublicKey()), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	players, admins := list("players", ann), list("admins", boss)
	s, addr, _ := startServer(t, func(o *Options) { o.Keys, o.Players, o.Admins = true, players, admins })
	// A client with several keys gets in with the right one.
	connect(t, addr, "ann", "", false, ssh.PublicKeys(stranger, ann))
	connect(t, addr, "boss", "", false, ssh.PublicKeys(boss))
	eventually(t, "ann", has(s, "ANN"))
	eventually(t, "boss", has(s, "BOSS"))
	told := ""
	ask := ssh.KeyboardInteractive(func(_, text string, _ []string, _ []bool) ([]string, error) { told += text; return nil, nil })
	refused := func(why string) {
		t.Helper()
		c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "x", Auth: []ssh.AuthMethod{ssh.PublicKeys(stranger), ask}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err == nil {
			c.Close()
			t.Error("a stranger got in:", why)
		}
	}
	refused("not on the list")
	if !strings.Contains(told, "invited") {
		t.Errorf("told %q", told)
	}
	if err := os.Remove(players); err != nil {
		t.Fatal(err)
	}
	refused("no list")
}

// An admin whose client offers another key first is no attacker.
func TestWrongKeyForAdminIsNoStrike(t *testing.T) {
	t.Parallel()
	s, addr := startPublic(t)
	for range strikeLimit + 1 {
		p := connect(t, addr, "boss", "admin who", true, ssh.PublicKeys(newKey(t)), noKey())
		<-p.closed
		if !strings.Contains(p.text(), "not in the admins file") {
			t.Fatalf("%q", p.text())
		}
	}
	if s.guard.Blocked("203.0.113.7", time.Now()) {
		t.Error("blocked")
	}
}

func TestAdminMovesPlayers(t *testing.T) {
	t.Parallel()
	s, addr, _ := withAdmin(t)
	connect(t, addr, "ann", "", false, noKey())
	eventually(t, "ann", has(s, "ANN"))
	if out := s.admin(&guest{}, "team ann"); !strings.Contains(out, "only teams") {
		t.Errorf("in ffa: %q", out)
	}
	s.admin(&guest{}, "mode teams")
	if out := s.admin(&guest{}, "team ann"); out != "ANN is now on Team 2" {
		t.Errorf("%q", out)
	}
	if out := s.admin(&guest{}, "team nobody"); !strings.Contains(out, "no player") {
		t.Errorf("%q", out)
	}
	if fits, line := s.hints("team a"); line != "team ANN" || len(fits) != 2 || fits[1].help != "now on Team 2" {
		t.Errorf("%q %v", line, fits)
	}
}

func TestSuffixesDoNotPileUp(t *testing.T) {
	s, _, _ := startServer(t)
	one, two := &guest{name: "ann"}, &guest{name: "ann"}
	s.enter(one)
	s.enter(two)
	s.named(&guest{}, "ANN-2")
	if two.name != "ann-2" && two.name != "ann-3" {
		t.Errorf("became %q", two.name)
	}
}

func TestRateLimit(t *testing.T) {
	t.Parallel()
	const rate = 20000
	_, addr, _ := startServer(t, func(o *Options) { o.Rate = rate })
	p := join(t, addr, "ann", "")
	eventually(t, "frames", func() bool { return p.frames.Load() > 3 })
	io.WriteString(p.in, "wd")
	from, start := len(p.text()), time.Now()
	for time.Since(start) < 4*time.Second {
		io.WriteString(p.in, "d")
		time.Sleep(50 * time.Millisecond)
	}
	got := float64(len(p.text())-from) / time.Since(start).Seconds()
	if got > rate*1.3 || got < rate*.3 {
		t.Errorf("%.0f bytes a second", got)
	}
}

func TestGameSurvivesACrash(t *testing.T) {
	key, err := LoadHostKey(filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := scores.Open(filepath.Join(t.TempDir(), "scores.json"))
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	s := New(key, Options{FPS: 30, Rules: game.Rules{Mode: "ffa", CPU: "easy"}}, store, slog.New(slog.NewTextHandler(logs, nil)))
	stopped := false
	s.stop = func() { stopped = true }
	s.world.Join("ann")
	now := time.Now()
	s.world.Tanks = append(s.world.Tanks, &game.Tank{ID: 99, CPU: true, Class: 77}) // no such class
	s.step(.03, now)
	if !strings.Contains(logs.String(), "game crashed") || stopped {
		t.Fatalf("stopped %v, log %q", stopped, logs)
	}
	s.step(.03, now)
	if len(s.world.Tanks) != 3 || s.world.Players() != 1 {
		t.Errorf("%d tanks", len(s.world.Tanks))
	}
	s.world.Tanks = append(s.world.Tanks, &game.Tank{ID: 99, CPU: true, Class: 77})
	if s.step(.03, now.Add(time.Second)); !stopped {
		t.Error("goes on although it keeps crashing")
	}
}

// An admin's key counts wherever it is among several; others keep their first.
func TestAdminKeyAmongSeveral(t *testing.T) {
	t.Parallel()
	s, addr, boss := withAdmin(t)
	first := newKey(t)
	who := func(keys ...ssh.Signer) string {
		p := connect(t, addr, "x", "admin who", true, ssh.PublicKeys(keys...), noKey())
		<-p.closed
		return p.text()
	}
	if out := who(first, newKey(t), boss); !strings.Contains(out, "nobody") {
		t.Errorf("admin key last: %q", out)
	}
	if out := who(first, newKey(t)); !strings.Contains(out, "not in the admins file") {
		t.Errorf("no admin key: %q", out)
	}
	many := []ssh.Signer{first}
	for range 9 {
		many = append(many, newKey(t))
	}
	connect(t, addr, "ann", "", false, ssh.PublicKeys(many...), noKey())
	eventually(t, "ann", has(s, "ANN"))
	s.mu.Lock()
	defer s.mu.Unlock()
	for g := range s.guests {
		if g.key != ssh.FingerprintSHA256(first.PublicKey()) {
			t.Error("her record is not kept under her first key")
		}
	}
}

// Some clients use nothing but keys. They get in at the second try.
func TestClientsWithOnlyKeys(t *testing.T) {
	t.Parallel()
	_, addr, boss := withAdmin(t)
	dial := func(k ssh.Signer) error {
		c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "x", Auth: []ssh.AuthMethod{ssh.PublicKeys(k)}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err == nil {
			c.Close()
		}
		return err
	}
	if err := dial(boss); err != nil {
		t.Error("the admin:", err)
	}
	k := newKey(t)
	dial(k)
	eventually(t, "let in", func() bool { return dial(k) == nil })
}
