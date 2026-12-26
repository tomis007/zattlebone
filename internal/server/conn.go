package server

import (
	"net"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	handshakeWait = 2 * time.Minute // people read the "are you sure" question
)

// helloConn drops connections that do not start talking SSH promptly, but is
// patient with those that do.
type helloConn struct {
	net.Conn
	start time.Time
	hello []byte
	ssh   bool
}

func (c *helloConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if len(c.hello) < 4 && n > 0 {
		c.hello = append(c.hello, b[:min(n, 4-len(c.hello))]...)
		if string(c.hello) == "SSH-" {
			c.ssh = true
			c.Conn.SetDeadline(c.start.Add(handshakeWait))
		}
	}
	return n, err
}

// playerChannel closes the whole connection when a write gets stuck, so a
// terminal that stops reading cannot keep its tank.
type playerChannel struct {
	ssh.Channel
	conn ssh.Conn
	wait time.Duration
}

func (c *playerChannel) Write(b []byte) (int, error) {
	stuck := time.AfterFunc(c.wait, func() { c.conn.Close() })
	defer stuck.Stop()
	return c.Channel.Write(b)
}
