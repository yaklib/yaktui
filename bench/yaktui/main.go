package main

import (
	"log"

	"github.com/yaklib/yaktui"
	"github.com/yaklib/yaktui/bench/model"
)

var (
	bar    = yaktui.Style{Fg: yaktui.RGB(255, 255, 255), Bg: yaktui.RGB(40, 60, 120), Attr: yaktui.Bold}.ID()
	text   = yaktui.Style{Fg: yaktui.RGB(200, 200, 200)}.ID()
	sel    = yaktui.Style{Fg: yaktui.RGB(0, 0, 0), Bg: yaktui.RGB(255, 200, 80)}.ID()
	values = [2]yaktui.StyleID{
		yaktui.Style{Fg: yaktui.RGB(80, 220, 120)}.ID(),
		yaktui.Style{Fg: yaktui.RGB(240, 90, 90)}.ID(),
	}
)

func draw(r yaktui.Region, m *model.Model) {
	m.Lock()
	defer m.Unlock()
	head, r := r.SplitTop(1)
	foot, body := r.SplitBottom(1)

	head.Line(0, bar).Text(" bench  tick ").Int(int(m.Tick), 8, '0').Text("  sel ").Int(m.Sel, 4, '0').Fill()
	for y := range body.H {
		i := m.Top + y
		if i >= model.Items {
			body.Line(y, 0).Fill()
			continue
		}
		st, val := text, values[m.Values[i]&1]
		if i == m.Sel {
			st, val = sel, sel
		}
		body.Line(y, st).Text("  ").Int(i, 4, '0').Text("  item-").Int(i, 4, '0').Text("  ").
			Style(val).Int(int(m.Values[i]), 6, ' ').Fill()
	}
	foot.Line(0, bar).Text(" j/k move  s start  q quit").Fill()
}

func main() {
	t, err := yaktui.Open(yaktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer t.Close()

	var m model.Model
	move := func(d int) {
		m.Lock()
		defer m.Unlock()
		m.Move(d, t.Screen().Region().H-2)
	}
	for {
		draw(t.Screen().Region(), &m)
		if err := t.Flush(); err != nil {
			return
		}
		// Batch up to 64 keys per frame. Wake-only frames need no extra read.
		ev := t.Wait()
		for n := 1; ; n++ {
			switch {
			case ev.Kind == yaktui.EventQuit, ev.Is('q'):
				return
			case ev.Is('j'):
				move(1)
			case ev.Is('k'):
				move(-1)
			case ev.Is('s'):
				go model.Feed(func() {
					m.Lock()
					m.Step()
					m.Unlock()
					t.Wake()
				})
			}
			if n >= 64 || ev.Kind != yaktui.EventKey {
				break
			}
			var ok bool
			ev, ok = t.Poll()
			if !ok {
				break
			}
		}
	}
}
