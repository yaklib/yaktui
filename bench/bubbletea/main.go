package main

import (
	"fmt"
	"log"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/yaklib/yaktui/bench/model"
)

// Plain escape sequences rather than Lip Gloss, which would only add cost.
const (
	bar   = "\x1b[1;38;2;255;255;255;48;2;40;60;120m"
	text  = "\x1b[38;2;200;200;200m"
	sel   = "\x1b[38;2;0;0;0;48;2;255;200;80m"
	reset = "\x1b[m"
)

var values = [2]string{"\x1b[38;2;80;220;120m", "\x1b[38;2;240;90;90m"}

type tick struct{}

type app struct {
	m    *model.Model
	w, h int
}

var p *tea.Program

func (a app) Init() tea.Cmd { return nil }

func (a app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = msg.Width, msg.Height
	case tick:
		a.m.Step()
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q":
			return a, tea.Quit
		case "s":
			go model.Feed(func() { p.Send(tick{}) })
		case "j":
			a.m.Move(1, a.h-2)
		case "k":
			a.m.Move(-1, a.h-2)
		}
	}
	return a, nil
}

func (a app) View() tea.View {
	var b strings.Builder
	if a.h > 2 {
		b.Grow(a.h * (a.w + 64))
		fmt.Fprintf(&b, bar+"%-*s"+reset+"\n", a.w, fmt.Sprintf(" bench  tick %08d  sel %04d", a.m.Tick, a.m.Sel))
		for i := a.m.Top; i < a.m.Top+a.h-2; i++ {
			if i < model.Items {
				st, val := text, reset+values[a.m.Values[i]&1]
				if i == a.m.Sel {
					st, val = sel, ""
				}
				fmt.Fprintf(&b, "%s  %04d  item-%04d  %s%6d%s%*s"+reset, st, i, i, val, a.m.Values[i], st, a.w-25, "")
			}
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, bar+"%-*s"+reset, a.w, " j/k move  s start  q quit")
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

func main() {
	p = tea.NewProgram(app{m: new(model.Model)})
	if _, err := p.Run(); err != nil {
		log.Fatal(err)
	}
}
