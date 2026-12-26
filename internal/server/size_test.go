package server

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// Everyone is welcomed before the start screen, whatever the size of the window,
// and the message follows that size.
func TestWelcome(t *testing.T) {
	srv, addr, _ := startServer(t)
	open := func(command string, cols, rows int) (sess *ssh.Session, in io.Writer, out *syncBuffer) {
		conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "ann", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		if sess, err = conn.NewSession(); err != nil {
			t.Fatal(err)
		}
		out = &syncBuffer{}
		sess.Stdout = out
		in, _ = sess.StdinPipe()
		sess.RequestPty("xterm", rows, cols, nil)
		if command == "" {
			sess.Shell()
		} else {
			sess.Start(command)
		}
		io.WriteString(in, "\x1b[?6c")
		go func() { // answer pings, or few frames come
			for last := ""; ; time.Sleep(20 * time.Millisecond) {
				all := pingPattern.FindAllStringSubmatch(out.String(), -1)
				if len(all) == 0 || all[len(all)-1][1] == last {
					continue
				}
				last = all[len(all)-1][1]
				if _, err := fmt.Fprintf(in, "\x1b[1;%sR", last); err != nil {
					return
				}
			}
		}()
		return sess, in, out
	}
	// has waits for text, and for the start screen of a small window if text is empty.
	has := func(out *syncBuffer, text string) {
		t.Helper()
		if text == "" {
			text = "CHOOSE"
		}
		eventually(t, fmt.Sprintf("%q", text), func() bool { return strings.Contains(out.String(), text) })
	}

	// In small windows the text is made of characters.
	sess, _, out := open("", 80, 24)
	has(out, "80 X 24")
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(out.String(), "CHOOSE") {
		t.Error("did not wait")
	}
	sess.WindowChange(22, 78)
	has(out, "78 X 22")
	for _, want := range []string{"WELCOME ANN", "BEST 266 X 80", "ADJUST FONT SIZE", "MAKE IT AT LEAST 80 X 24"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q", want)
		}
	}
	sess.WindowChange(24, 80)
	before := strings.Count(out.String(), "PRESS")
	eventually(t, "flashing", func() bool { return strings.Count(out.String(), "PRESS") >= before+2 })

	_, in, out := open("", 80, 24)
	has(out, "266 X 80")
	io.WriteString(in, "x")
	has(out, "")

	sess, in, out = open("", 80, 24)
	has(out, "PRESS ANY KEY")
	io.WriteString(in, "\x1b")
	if err := sess.Wait(); err != nil {
		t.Error(err)
	}

	_, in, out = open("", maxCols, maxRows) // the best size is welcomed too
	has(out, "\x1b[?2026l")
	io.WriteString(in, " ")
	time.Sleep(300 * time.Millisecond)
	if names(srv) != "" {
		t.Error("no welcome at the largest size")
	}
	io.WriteString(in, " ")
	eventually(t, "joined", func() bool { return strings.Contains(names(srv), "ANN") })
}
