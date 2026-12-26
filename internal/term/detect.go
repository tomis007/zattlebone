package term

import (
	"fmt"
	"strings"
)

const (
	// EnterScreen switches to a clean screen, hides the cursor, and asks for
	// focus events and key releases. LeaveScreen undoes it.
	EnterScreen = "\x1b[?1049h\x1b[?25l\x1b[?1004h\x1b[>27u\x1b[48;2;0;0;0m\x1b[2J"
	LeaveScreen = "\x1b[<u\x1b[?1004l\x1b[0m\x1b[2J\x1b[?25h\x1b[?1049l"
	// Probe asks about key releases, and then for the terminal's kind. Every
	// terminal answers that, which ends the wait.
	Probe = "\x1b[?u\x1b[c"
)

// Ping makes a terminal send a reply once it has caught up. The number, which
// must not exceed the width of the screen, comes back in the reply: it is the
// column of the hidden cursor.
func Ping(n int) string { return fmt.Sprintf("\x1b[1;%dH\x1b[6n", n) }

// ParsePong returns the number in a reply to Ping.
func ParsePong(reply string) (n int, ok bool) {
	if !strings.HasPrefix(reply, "[1;") || !strings.HasSuffix(reply, "R") {
		return 0, false
	}
	_, err := fmt.Sscanf(reply, "[1;%dR", &n)
	return n, err == nil
}

// IsDeviceReply reports whether r answers the last question in Probe.
func IsDeviceReply(r string) bool { return strings.HasPrefix(r, "[?") && strings.HasSuffix(r, "c") }
