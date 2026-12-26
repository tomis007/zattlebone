package term

import (
	"bytes"
	"strconv"
	"strings"
)

// Key is a key press, repeat or release. Those the game has no use for have no
// name, but still show that someone is there.
type Key struct {
	Name    string
	Text    string // what it types, for a line of text
	Release bool
	Repeat  bool
}

// ParseInput splits raw terminal bytes into keys and terminal replies.
// Incomplete sequences are returned in rest.
func ParseInput(b []byte) (keys []Key, replies []string, rest []byte) {
	for len(b) > 0 {
		if b[0] != 0x1b {
			keys = append(keys, Key{Name: plainKey(int(b[0])), Text: typed(int(b[0]))})
			b = b[1:]
			continue
		}
		if len(b) == 1 {
			return keys, replies, b
		}
		switch b[1] {
		case '_', 'P', ']': // APC, DCS, OSC
			end, n := bytes.Index(b, []byte("\x1b\\")), 2
			if bel := bytes.IndexByte(b, 7); b[1] == ']' && bel >= 0 && (end < 0 || bel < end) {
				end, n = bel, 1
			}
			if end < 0 {
				return keys, replies, b
			}
			replies = append(replies, string(b[1:end]))
			b = b[end+n:]
		case 0x1b: // Esc with something after it
			if len(b) == 2 {
				return keys, replies, b
			}
			if b[2] == '[' || b[2] == 'O' {
				k, r, left := ParseInput(b[1:sequenceEnd(b, 3)])
				if len(left) > 0 {
					return keys, replies, b
				}
				if len(k) > 0 && len(r) == 0 { // Alt with an arrow or the like: not used
					keys = append(keys, Key{})
					b = b[sequenceEnd(b, 3):]
					continue
				}
			}
			keys = append(keys, Key{Name: "esc"})
			b = b[1:]
		case '[', 'O':
			if b[1] == 'O' && len(b) > 2 && !strings.ContainsRune("ABCDFHPQRS", rune(b[2])) {
				keys = append(keys, Key{}) // Alt+O, not the start of an arrow key
				b = b[2:]
				continue
			}
			i := 2
			for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
				i++
			}
			if i == len(b) {
				return keys, replies, b
			}
			if k, ok := csiKey(string(b[2:i]), b[i]); ok {
				keys = append(keys, k)
			} else if b[1] == 'O' { // F1 to F4, Home and End
				keys = append(keys, Key{})
			} else {
				replies = append(replies, string(b[1:i+1]))
			}
			b = b[i+1:]
		default:
			keys = append(keys, Key{}) // Alt with a key: not used
			b = b[2:]
		}
	}
	return keys, replies, nil
}

// sequenceEnd returns the index just past the sequence whose parameters start
// at i, or the end of b if it is incomplete.
func sequenceEnd(b []byte, i int) int {
	for ; i < len(b); i++ {
		if b[i] >= 0x40 && b[i] <= 0x7e {
			return i + 1
		}
	}
	return len(b)
}

func plainKey(c int) string {
	switch {
	case c == 3:
		return "quit"
	case c == 8, c == 127:
		return "backspace"
	case c == 9:
		return "tab"
	case c == 13:
		return "enter"
	case c == 27:
		return "esc"
	case c == 32:
		return "space"
	case c > 32 && c < 127:
		return strings.ToLower(string(rune(c)))
	}
	return ""
}

func typed(c int) string {
	if c >= 32 && c < 127 {
		return string(rune(c))
	}
	return ""
}

func csiKey(params string, final byte) (Key, bool) {
	arrows := map[byte]string{'A': "w", 'B': "s", 'C': "d", 'D': "a"}
	// The rest are F5, Home, Delete, Shift+Tab and so on. F3 is left out where it
	// looks like the position of the cursor.
	if strings.ContainsAny(params, "?<=>") || arrows[final] == "" && !strings.ContainsRune("u~HFEZPQS", rune(final)) {
		return Key{}, false
	}
	p := strings.Split(params, ";")
	mods, event := 1, "1"
	if len(p) > 1 {
		m, e, ok := strings.Cut(p[1], ":")
		if m != "" { // left out when there are none
			mods, _ = strconv.Atoi(m)
		}
		if ok {
			event = e
		}
	}
	name, text := arrows[final], ""
	if final == 'u' {
		code, _, _ := strings.Cut(p[0], ":")
		n, _ := strconv.Atoi(code)
		name = plainKey(n)
		if (mods-1)&^(64|128) == 0 { // Caps Lock and Num Lock do not count
			text = typed(n)
		}
		if len(p) > 2 { // the terminal says what it types, shift and all
			n, _ := strconv.Atoi(p[2])
			text = typed(n)
		}
		if event != "3" && mods > 0 && (mods-1)&4 != 0 {
			name = ""
			if n == 'c' {
				name = "quit"
			}
		}
	}
	return Key{name, text, event == "3", event == "2"}, true
}
