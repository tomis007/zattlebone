package term

import (
	"bytes"
	"strings"
	"testing"
	"zattlebone/internal/render"
)

func TestCharactersWithShades(t *testing.T) {
	f, e := render.NewFrame(400, 160), &Encoder{}
	var out bytes.Buffer
	send := func() string {
		out.Reset()
		e.Encode(&out, f)
		return out.String()
	}
	send()
	if again := send(); len(again) > 30 {
		t.Errorf("sent an unchanged frame: %q", again)
	}
	for y := range 4 { // one cell at column 3, row 2
		f.Fills[(4+y)*f.W+4], f.Fills[(4+y)*f.W+5] = render.Red*render.Levels+1, render.Red*render.Levels+1
	}
	f.Pix[4*f.W+4] = render.Red*render.Levels + 5
	if got, want := send(), "\x1b[2;3H\x1b[38;5;203m\x1b[48;5;52m\u2801\x1b[48;5;16m"; !strings.Contains(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
	f.Clear()
	if got := send(); !strings.Contains(got, "\x1b[2;3H\x1b[48;5;16m ") {
		t.Errorf("not cleared: %q", got)
	}
}
