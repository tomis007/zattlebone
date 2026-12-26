package server

import (
	"fmt"
	"slices"
	"strings"
	"zattlebone/internal/game"
	"zattlebone/internal/term"
)

// hint is something an admin can type, and what it does.
type hint struct{ text, help string }

var commands = []hint{
	{"who", "list who is connected"},
	{"say TEXT", "show everyone a message"},
	{"kick NAME", "remove a player"},
	{"ban NAME [MINUTES]", "remove a player and keep them out, 60 minutes if not given"},
	{"unban", "lift every ban"},
	{"mode NAME [WIN]", "change the kind of game, and what wins a round"},
	{"arena NAME", "play in one arena, or take turns with all"},
	{"team NAME", "move a player to the other side"},
	{"cpu SKILL", "change how good the CPUs are"},
	{"next", "start a new round in the next arena"},
	{"stop [SECONDS]", "stop the server after a countdown; stop off cancels"},
}

func adminHelp() string {
	var b strings.Builder
	for _, c := range commands {
		fmt.Fprintf(&b, "%-20s %s\n", c.text, c.help)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// choices are the values a command's first argument can have.
func (s *Server) choices(command string) (out []hint) {
	switch command {
	case "kick", "ban":
		s.mu.Lock()
		defer s.mu.Unlock()
		for g := range s.guests {
			if g.playing {
				out = append(out, hint{g.name, g.ip})
			} else {
				out = append(out, hint{g.name, g.ip + "  (start screen)"})
			}
		}
		slices.SortFunc(out, func(a, b hint) int { return strings.Compare(a.text, b.text) })
	case "team":
		for _, t := range s.world.Snapshot().Tanks {
			if !t.CPU && t.Team > 0 {
				out = append(out, hint{t.Name, "now on " + s.world.Snapshot().Rules.TeamName(t.Team)})
			}
		}
	case "mode":
		return []hint{{"ffa", "everyone for themselves"}, {"teams", "two teams, most kills"}, {"coop", "players against CPUs"},
			{"ctf", "capture the flag"}, {"hill", "hold the circle in the middle"}}
	case "arena":
		for _, a := range game.Arenas {
			out = append(out, hint{strings.ToLower(a.Name), ""})
		}
		return append(out, hint{"all", "a new one each round"})
	case "cpu":
		return []hint{{"easy", ""}, {"normal", ""}, {"hard", ""}, {"adaptive", "better as the players score"}}
	case "stop":
		return []hint{{"off", "keep the server running after all"}}
	}
	return out
}

// hints lists what fits the line so far, and the line with its last word
// completed as far as that is certain.
func (s *Server) hints(line string) (fits []hint, completed string) {
	command, arg, inArg := strings.Cut(line, " ")
	command = strings.ToLower(command)
	from, word, before := commands, command, ""
	if inArg {
		from, word, before = s.choices(command), strings.TrimLeft(arg, " "), command+" "
		if strings.Contains(word, " ") { // past the first argument
			word, _, _ = strings.Cut(word, " ")
			before = ""
		}
	}
	common := ""
	for _, h := range from {
		name, rest, _ := strings.Cut(h.text, " ")
		if len(name) < len(word) || !strings.EqualFold(name[:len(word)], word) {
			continue
		}
		if rest != "" {
			name += " "
		}
		if len(fits) == 0 {
			common = name
		}
		for !strings.HasPrefix(name, common) {
			common = common[:len(common)-1]
		}
		fits = append(fits, h)
	}
	completed = line
	if len(common) > len(word) && (!inArg || before != "") {
		completed = before + common
	}
	if inArg {
		for _, c := range commands { // keep the command itself in view
			if name, _, _ := strings.Cut(c.text, " "); name == command {
				fits = append([]hint{c}, fits...)
			}
		}
	}
	return fits, completed
}

// console is where an admin types commands during the game: a panel of the
// terminal's own text below the picture.
type console struct {
	server     *Server
	by         *guest
	open       bool
	line, last string
	answer     []string // to the last command, until something is typed
}

// allowed reports whether its owner is still an admin: the file may have changed
// since they connected.
func (c *console) allowed() bool { return c.server.isAdmin(c.by.key) }

// panelRows is how much of a terminal the console takes.
func (c *console) panelRows(rows int) int {
	if c == nil || !c.open || rows < 3 { // the picture needs two
		return 0
	}
	return min(15, rows*3/5)
}

func (c *console) key(k term.Key) {
	switch {
	case !c.allowed():
		c.open = false
	case k.Name == "esc":
		c.open = false
	case k.Name == "enter":
		if c.line = strings.TrimSpace(c.line); c.line != "" {
			c.answer = strings.Split(c.server.admin(c.by, c.line), "\n")
			c.last, c.line = c.line, ""
		}
	case k.Name == "backspace":
		c.line = c.line[:max(0, len(c.line)-1)]
	case k.Name == "tab":
		_, c.line = c.server.hints(c.line)
	case k.Name == "w" && k.Text == "": // up
		c.line, c.answer = c.last, nil
	case c.line == "" && (k.Text == "/" || k.Text == ":"): // already open
	case k.Text != "" && len(c.line) < 80:
		c.line += k.Text
		c.answer = nil
	}
}

// Colours of the console's text.
const (
	inkBright = "\x1b[38;2;225;240;228m"
	inkGreen  = "\x1b[38;2;70;255;120m"
	inkDim    = "\x1b[38;2;143;171;149m"
)

// draw returns the panel for the given rows of the terminal, counted from 1.
func (c *console) draw(top, rows, cols int) string {
	type part struct{ ink, text string }
	var body [][]part
	if c.answer != nil {
		for _, a := range c.answer {
			for len(a) > cols-4 && cols > 4 {
				at := strings.LastIndexByte(a[:cols-4], ' ')
				if at <= 0 {
					at = cols - 4
				}
				body = append(body, []part{{inkBright, a[:at]}})
				a = strings.TrimSpace(a[at:])
			}
			body = append(body, []part{{inkBright, a}})
		}
	} else {
		fits, _ := c.server.hints(c.line)
		for _, h := range fits {
			body = append(body, []part{{inkGreen, fmt.Sprintf("%-20s", h.text)}, {inkDim, h.help}})
		}
		if len(fits) == 0 {
			body = append(body, []part{{inkBright, "No such command. Backspace to see them all."}})
		}
	}
	room := max(1, rows-3) // besides the line above, the title and the prompt
	if len(body) > room {
		body = append(body[:room-1], []part{{inkDim, fmt.Sprintf("and %d more", len(body)-room+1)}})
	}
	if len(body) < room {
		body = append([][]part{nil}, body...)
	}
	lines := make([][]part, rows)
	copy(lines, append([][]part{
		{{inkDim, strings.Repeat("-", max(0, cols-4))}},
		{{inkBright, "ADMIN   "}, {inkDim, "Enter run   Tab complete   Up last command   Esc back to game"}},
	}, body...))
	typed := c.line
	if most := max(0, cols-7); len(typed) > most {
		typed = typed[len(typed)-most:]
	}
	lines[rows-1] = []part{{inkGreen, "> "}, {inkBright, typed}, {"\x1b[7m", " "}}

	var b strings.Builder
	for i, l := range lines {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[48;2;0;0;0m\x1b[K  ", top+i)
		left := cols - 3
		for _, p := range l {
			text := p.text[:min(len(p.text), max(0, left))]
			left -= len(text)
			b.WriteString(p.ink + text)
		}
		b.WriteString("\x1b[27m")
	}
	return b.String()
}
