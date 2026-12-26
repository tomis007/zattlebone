package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zattlebone/internal/game"

	"golang.org/x/crypto/ssh"
)

var (
	errKicked = errors.New("kicked")
	errBanned = errors.New("banned")
)

// guest is someone connected: who they are, and how to remove them.
type guest struct {
	conn       int64
	ip, group  string
	key        string // fingerprint of their SSH key, or empty
	asked      string // the name they came with
	name       string // in the game, or a label like it; nobody else here has it
	playing    bool
	disconnect context.CancelCauseFunc
}

// keyFile remembers the keys in a file until the file changes.
type keyFile struct {
	mu   sync.Mutex
	when time.Time
	size int64
	keys map[string]bool // by fingerprint
}

func (s *Server) isAdmin(key string) bool { return s.listed(&s.admins, s.opt.Admins, key) }

// anyAdmin reports whether the admins file lists anyone.
func (s *Server) anyAdmin() bool {
	s.isAdmin("any") // reads the file again if it changed
	s.admins.mu.Lock()
	defer s.admins.mu.Unlock()
	return len(s.admins.keys) > 0
}

// mayPlay reports whether this key is let in: any is, and none at all, unless
// there is a file of players. Admins always are.
func (s *Server) mayPlay(key string) bool {
	return s.opt.Players == "" || s.listed(&s.players, s.opt.Players, key) || s.isAdmin(key)
}

// listed looks a key up in a file that has a public key on each line. Changes to
// it count at once. A file that cannot be read lists nobody.
func (s *Server) listed(a *keyFile, path, key string) bool {
	if key == "" || path == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := os.Stat(path)
	if err == nil && a.keys != nil && st.ModTime().Equal(a.when) && st.Size() == a.size {
		return a.keys[key]
	}
	a.keys = nil
	var b []byte
	if err == nil {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.log.Error("could not read keys", "err", err)
		}
		return false
	}
	a.keys, a.when, a.size = map[string]bool{}, st.ModTime(), st.Size()
	for _, line := range strings.Split(string(b), "\n") {
		if k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line)); err == nil {
			a.keys[ssh.FingerprintSHA256(k)] = true
		}
	}
	return a.keys[key]
}

// enter lists a guest and returns the name they get.
func (s *Server) enter(g *guest) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.asked = g.name
	g.name = s.label(g)
	s.guests[g] = true
	return g.name
}

// label makes the name a guest gave fit for commands: one short word that
// nobody else has, or a ban could hit the wrong person.
func (s *Server) label(g *guest) string {
	base := strings.ReplaceAll(strings.TrimSpace(printable(g.asked, 16)), " ", "_")
	if base == "" {
		base = "unnamed"
	}
	name := base
	taken := func() bool {
		for o := range s.guests {
			if o != g && strings.EqualFold(o.name, name) {
				return true
			}
		}
		return false
	}
	for i := 2; taken(); i++ {
		name = base + "-" + strconv.Itoa(i)
	}
	return name
}

func (s *Server) exit(g *guest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.guests, g)
}

func (s *Server) named(g *guest, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.name, g.playing = name, true
	for o := range s.guests { // someone on the start screen may have been called that
		if o != g && !o.playing && strings.EqualFold(o.name, name) {
			o.name = s.label(o)
		}
	}
}

// banned reports whether this key was banned. Addresses are up to the guard.
func (s *Server) banned(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return key != "" && time.Now().Before(s.bans[key])
}

// admin carries out a command and returns what to tell the admin.
func (s *Server) admin(by *guest, line string) string {
	words := strings.Fields(line)
	if len(words) == 0 {
		return adminHelp()
	}
	s.log.Info("admin", "conn", by.conn, "name", by.name, "command", brief(line, 200))
	arg := func(i int) string {
		if i < len(words) {
			return words[i]
		}
		return ""
	}
	change := func(alter func(*game.Rules)) string {
		if err := s.world.Change(alter); err != nil {
			return err.Error()
		}
		r := s.world.Snapshot()
		return r.Arena + ", " + r.Rules.Mode + ": " + r.Rules.Aim()
	}
	switch cmd := strings.ToLower(words[0]); cmd {
	case "who":
		return s.who()
	case "say":
		text := printable(strings.TrimSpace(strings.TrimSpace(line)[len(words[0]):]), 60)
		if text == "" {
			return "say what?"
		}
		s.world.Announce(text, 6)
		return "said"
	case "kick", "ban":
		minutes := 60
		if arg(2) != "" {
			n, err := strconv.Atoi(arg(2))
			if err != nil || n < 1 || n > 60*24*365 {
				return "minutes must be a number from 1"
			}
			minutes = n
		}
		return s.remove(by, arg(1), cmd == "ban", time.Duration(minutes)*time.Minute)
	case "unban":
		s.mu.Lock()
		clear(s.bans)
		s.mu.Unlock()
		s.guard.Clear()
		return "every ban and block is lifted"
	case "mode":
		win := -1
		if arg(2) != "" {
			n, err := strconv.Atoi(arg(2))
			if err != nil || n < 0 {
				return "the win must be a number"
			}
			win = n
		}
		return change(func(r *game.Rules) {
			if r.Mode, r.Win = strings.ToLower(arg(1)), win; win < 0 {
				r.Win = game.DefaultWin(r.Mode)
			}
		})
	case "arena":
		if arg(1) == "" {
			return "which arena?"
		}
		return change(func(r *game.Rules) {
			if r.Arena = arg(1); strings.EqualFold(r.Arena, "all") {
				r.Arena = ""
			}
		})
	case "team":
		if arg(1) == "" {
			return "which player?"
		}
		text, err := s.world.SwitchTeam(arg(1))
		if err != nil {
			return err.Error()
		}
		return text
	case "cpu":
		skill := strings.ToLower(arg(1))
		if err := s.world.SetCPU(skill); err != nil {
			return err.Error()
		}
		return "CPU skill is now " + skill
	case "next":
		return change(func(*game.Rules) {})
	case "stop":
		return s.stopLater(arg(1))
	case "help":
		return adminHelp()
	}
	return "unknown command; help lists them"
}

func (s *Server) who() string {
	line := s.line.look(nil).line
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for g := range s.guests {
		text := fmt.Sprintf("%-20s %s", printable(g.name, 20), g.ip)
		if at := slices.Index(line, g); at >= 0 {
			text += fmt.Sprintf("  (number %d in line)", at+1)
		} else if !g.playing {
			text += "  (start screen)"
		}
		out = append(out, text)
	}
	if len(out) == 0 {
		return "nobody is connected"
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

// remove disconnects a player by name. A ban also refuses their key and address.
func (s *Server) remove(by *guest, name string, ban bool, long time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	find := func(playing bool) *guest {
		for g := range s.guests {
			if g.playing == playing && strings.EqualFold(g.name, name) {
				return g
			}
		}
		return nil
	}
	g := find(true)
	if g == nil {
		g = find(false)
	}
	if g != nil {
		if !ban {
			g.disconnect(errKicked)
			return "kicked " + g.name
		}
		if g == by || g.key != "" && g.key == by.key {
			return "that would ban you too"
		}
		done := "banned " + g.name + " for " + long.String()
		if g.key != "" {
			s.bans[g.key] = time.Now().Add(long)
		}
		away := g.group != by.group // people at home share an address
		if away {
			s.guard.Block(g.group, time.Now().Add(long))
		} else if g.key == "" {
			done = "you share an address and they have no key, so " + g.name + " was only kicked"
		}
		for o := range s.guests { // their other connections go too
			if o == g || g.key != "" && o.key == g.key || away && o.group == g.group {
				o.disconnect(errBanned)
			}
		}
		return done
	}
	return "nobody here is called " + printable(name, 20)
}

// stopLater warns everyone, then ends the server. Something else, such as
// systemd, has to start it again.
func (s *Server) stopLater(when string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	halt := func() { // a countdown that is running
		if s.stopping != nil {
			s.stopping()
			s.stopping = nil
		}
	}
	if when == "off" {
		halt()
		s.world.Announce("The server is staying up", 5)
		return "not stopping"
	}
	seconds := 60
	if when != "" {
		n, err := strconv.Atoi(when)
		if err != nil || n < 0 || n > 3600 {
			return "seconds must be a number up to 3600"
		}
		seconds = n
	}
	halt()
	ctx, cancel := context.WithCancel(context.Background())
	s.stopping = cancel
	go func() {
		for left := seconds; left > 0; left-- {
			if left == seconds || left%60 == 0 || left == 30 || left <= 10 {
				s.world.Announce(fmt.Sprintf("Server stops in %d seconds", left), 3)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
		s.stop()
	}()
	return fmt.Sprintf("stopping in %d seconds; stop off cancels", seconds)
}

// printable keeps text safe to show in other people's terminals.
func printable(text string, most int) string {
	var b []byte
	for i := 0; i < len(text) && len(b) < most; i++ {
		if c := text[i]; c >= 32 && c < 127 {
			b = append(b, c)
		}
	}
	return string(b)
}
