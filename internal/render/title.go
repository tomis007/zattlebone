package render

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/scores"
)

// bars compare the tanks on the start screen, each against the best.
var bars = []struct {
	name string
	of   func(game.Spec) float64
}{
	{"Speed", func(s game.Spec) float64 { return s.Speed }},
	{"Turning", func(s game.Spec) float64 { return s.Turn }},
	{"Shell speed", func(s game.Spec) float64 { return s.Shell }},
	{"Range", func(s game.Spec) float64 { return s.Range }},
	{"Hits to destroy", func(s game.Spec) float64 { return float64(s.Hits) }},
}

// RenderTitle draws the start screen, where players choose a tank. Nobody is in
// the game until they press a key here, which also keeps port scanners out.
func RenderTitle(f *Frame, w *game.World, name string, ui UI) {
	f.Clear()
	W, H := float64(f.W), float64(f.H)
	wide := W > f.adv*90 || f.big > 0
	table := H - f.lead*10 // where the bars begin
	v := NewView(f, 0, 0, 0, 1.2)
	v.horizon = H * .42
	v.Sky(w.Time)

	// The chosen tank is as large as fits above the bars.
	s, c := math.Sincos(1.2)
	dist := math.Max(11.5, 4.5+eye*v.focal/math.Max(1, table-v.horizon-f.lead*.8))
	at := slices.Index(game.Classes, ui.Class)
	if wide {
		n := len(game.Classes)
		for _, side := range []int{-1, 1} {
			next := game.Classes[(at+side+n)%n]
			ahead, right := dist*1.9, float64(side)*dist*1.9*W*.36/v.focal
			v.tank(next, s*ahead+c*right, 0, c*ahead-s*right, w.Time*.5, false)
			f.Text(W/2+float64(side)*W*.36, v.horizon+eye*v.focal/(dist*1.9-4)+f.lead*.4, next.String(), Green, .5)
		}
	}
	v.tank(ui.Class, s*dist, 0, c*dist, w.Time*.5, false)

	u := math.Max(1.5, math.Min(5, math.Round(W/134))) // narrow enough for the lists beside it
	f.Strokes(W/2-u*5.6*5, 2, u, u*5.6, "ZATTLEBONE", Red)
	f.Text(W/2, 4*math.Ceil((u*6+6)/4), "<  "+ui.Class.String()+"  >", White, .5)

	spec, x := ui.Class.Spec(), W/2-f.adv*20
	for i, b := range bars {
		y, best := table+f.lead*float64(i), 0.0
		for _, c := range game.Classes {
			best = math.Max(best, b.of(c.Spec()))
		}
		n := 12
		if i == len(bars)-1 {
			n = int(best) // hits are counted, not measured
		}
		f.Text(x, y, b.name, Green, 0)
		f.bar(x+f.adv*17, y, f.adv*23, n, int(math.Round(b.of(spec)/best*float64(n))))
	}
	f.Text(x, table+f.lead*float64(len(bars)), "E: "+spec.Ability.String()+", "+spec.Ability.Help(), White, 0)
	start := name + ", press space to start"
	if ui.Note != "" {
		start = ui.Note
	}
	f.Text(W/2, H-f.lead*3, start, White, .5)
	f.Text(W/2, H-f.lead*2, "A D choose   Space start   Tab controls   Esc quit", Green, .5)

	if ui.Screen == ControlsScreen {
		defer controls(f, ui.Class) // on top
	}
	if !wide {
		return
	}
	line := 1.0
	if W < 260 {
		line = 5 // below the name of the game
	}
	defer f.letters(f.big) // the lists in the corners keep small letters
	f.letters(0)
	m := f.adv * 2
	left := []string{w.Arena, w.Rules.Aim()}
	if len(ui.Scores) > 0 {
		left = append(left, "High score "+strconv.Itoa(ui.Scores[0].Points)+" "+ui.Scores[0].Name)
	}
	if r := ui.Record; r != nil && r.Rounds > 0 {
		rank, _ := r.Rank()
		left = append(left, fmt.Sprintf("Welcome back, %s", rank), fmt.Sprintf("%d kills, %d wins", r.Kills, r.Wins))
	}
	if r := ui.Record; r != nil {
		now := time.Now()
		c := scores.Today(now)
		left = append(left, "Today: "+c.Text, fmt.Sprintf("%d/%d so far", r.Progress(now), c.Goal))
	}
	for i, text := range left {
		f.Text(m, f.lead*(line+float64(i)), text, Green, 0)
	}
	f.Text(W-m, f.lead*line, "Connected "+strconv.Itoa(w.Players()), Green, 1)
	row := line + 1
	for _, t := range w.Tanks {
		if !t.CPU {
			f.Text(W-m, f.lead*row, fmt.Sprintf("%s  %-8s", t.Name, t.Class), Green, 1)
			row++
		}
	}
}

// bar shows on of n steps.
func (f *Frame) bar(x, y, wide float64, n, on int) {
	if f.big == 0 {
		cells := int(wide/f.adv) / n
		if cells < 1 {
			cells = 1
		}
		full := strings.Repeat("=", max(1, cells-1)) + " "
		f.Text(x, y, strings.Repeat(full, on), White, 0)
		f.Text(x+float64(len(full)*on)*f.adv, y, strings.Repeat(strings.ReplaceAll(full, "=", "."), n-on), Green, 0)
		return
	}
	step := wide / float64(n)
	y = math.Round(y) // whole dots, or the rows differ in brightness
	for i := range n {
		x0, x1 := x+float64(i)*step, x+(float64(i)+.8)*step
		if i < on {
			for dy := 0.0; dy <= f.cap; dy++ {
				f.Line(x0, y+dy, x1, y+dy, White, .6)
			}
			continue
		}
		f.Line(x0, y, x1, y, Green, .4)
		f.Line(x0, y+f.cap, x1, y+f.cap, Green, .4)
		f.Line(x0, y, x0, y+f.cap, Green, .4)
		f.Line(x1, y, x1, y+f.cap, Green, .4)
	}
}
