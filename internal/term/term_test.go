package term

import (
	"bytes"
	"strings"
	"testing"
	"zattlebone/internal/game"
	"zattlebone/internal/render"
)

func BenchmarkFrames(b *testing.B) {
	const cols, rows = 266, 79
	f, e, world := render.NewFrame(cols*2, rows*4), &Encoder{}, game.NewWorld()
	id, _, _ := world.Join("me")
	var out bytes.Buffer
	total, i := 0, 0
	for b.Loop() {
		i++
		world.SetInput(id, game.Input{Drive: 1, Turn: i / 60 % 2})
		world.Step(1. / 30)
		out.Reset()
		render.Render(f, world, world.Find(id), render.UI{})
		e.Encode(&out, f)
		total += out.Len()
	}
	b.ReportMetric(float64(total)/1024/float64(i), "KB/frame")
}

func TestParseKeys(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b\x1b[1;7R":    "esc|[1;7R", // Esc, then a reply
		"\x1b\x1b[A":       "|",         // Alt+Up
		"\x1bOq":           "q|",
		"\x1b[A":           "w|",
		"\x1b[119;5:3u":    "w-|", // W released while Ctrl is held
		"\x1b[99;5u":       "quit|",
		"\x1b[1;17R\x1b[O": "|[1;17R[O",
	} {
		keys, replies, rest := ParseInput([]byte(in))
		got := ""
		for _, k := range keys {
			got += k.Name
			if k.Release {
				got += "-"
			}
		}
		got += "|" + strings.Join(replies, "")
		if got != want || len(rest) > 0 {
			t.Errorf("%q: got %q, rest %q", in, got, rest)
		}
	}
	if n, ok := ParsePong("[1;17R"); !ok || n != 17 {
		t.Error("pong", n, ok)
	}
}

// Keys without a use still count as a sign of life, and replies do not.
func TestUnusedKeysCount(t *testing.T) {
	for _, in := range []string{"\x1bOP", "\x1bOR", "\x1b[15~", "\x1b[H", "\x1b[5~", "\x1b[3~", "\x1b[Z", "\x1bx", "\x1b\x1b[A", "\x1b[1;5P"} {
		if keys, replies, rest := ParseInput([]byte(in)); len(keys) != 1 || keys[0] != (Key{}) || len(replies)+len(rest) > 0 {
			t.Errorf("%q gave %+v, %q and %q", in, keys, replies, rest)
		}
	}
	for _, in := range []string{"\x1b[1;17R", "\x1b[?6c", "\x1b[?3u", "\x1b[I", "\x1b[O"} {
		if keys, replies, _ := ParseInput([]byte(in)); len(keys) != 0 || len(replies) != 1 {
			t.Errorf("%q gave %+v and %q", in, keys, replies)
		}
	}
}

func TestLockKeysStillType(t *testing.T) {
	for in, want := range map[string]string{"\x1b[97;65u": "a", "\x1b[47;129u": "/", "\x1b[97;;97u": "a", "\x1b[97;5u": ""} {
		if keys, _, _ := ParseInput([]byte(in)); len(keys) != 1 || keys[0].Text != want {
			t.Errorf("%q gave %+v", in, keys)
		}
	}
}
