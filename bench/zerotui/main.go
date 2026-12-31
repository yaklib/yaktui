package main

import (
	"log"

	"github.com/ZeroGCDev/zerotui/app"
	"github.com/ZeroGCDev/zerotui/buffer"
	"github.com/ZeroGCDev/zerotui/color"
	"github.com/ZeroGCDev/zerotui/geometry"
	"github.com/ZeroGCDev/zerotui/input"
	"github.com/ZeroGCDev/zerotui/layout"
	"github.com/ZeroGCDev/zerotui/style"
	"github.com/yaklib/yaktui/bench/model"
)

var (
	plain  = style.New(color.Default, color.Default)
	bar    = style.New(color.RGB(255, 255, 255), color.RGB(40, 60, 120)).WithAttr(style.Bold)
	text   = style.New(color.RGB(200, 200, 200), color.Default)
	sel    = style.New(color.RGB(0, 0, 0), color.RGB(255, 200, 80))
	values = [2]style.Style{
		style.New(color.RGB(80, 220, 120), color.Default),
		style.New(color.RGB(240, 90, 90), color.Default),
	}
)

type list struct {
	m   model.Model
	h   int
	buf []byte
}

func (l *list) Draw(b *buffer.Buffer, area geometry.Rect, _ *style.Theme) {
	l.m.Lock()
	defer l.m.Unlock()
	w, h := area.W, area.H
	l.h = h

	l.buf = append(l.buf[:0], " bench  tick "...)
	l.buf = digits(l.buf, l.m.Tick, 8, '0')
	l.buf = append(l.buf, "  sel "...)
	l.buf = digits(l.buf, uint32(l.m.Sel), 4, '0')
	b.SetBytes(0, 0, l.buf, bar)
	b.FillRect(len(l.buf), 0, w-len(l.buf), 1, ' ', bar)

	for y := 1; y < h-1; y++ {
		i := l.m.Top + y - 1
		if i >= model.Items {
			break
		}
		st, val := text, values[l.m.Values[i]&1]
		if i == l.m.Sel {
			st, val = sel, sel
		}
		l.buf = append(l.buf[:0], "  "...)
		l.buf = digits(l.buf, uint32(i), 4, '0')
		l.buf = append(l.buf, "  item-"...)
		l.buf = digits(l.buf, uint32(i), 4, '0')
		l.buf = append(l.buf, "  "...)
		b.SetBytes(0, y, l.buf, st)
		b.SetBytes(19, y, digits(l.buf[:0], l.m.Values[i], 6, ' '), val)
		b.FillRect(25, y, w-25, 1, ' ', st)
	}
	const help = " j/k move  s start  q quit"
	b.SetString(0, h-1, help, bar)
	b.FillRect(len(help), h-1, w-len(help), 1, ' ', bar)
}

func main() {
	l := new(list)
	theme := style.NordTheme().Clone()
	theme.Background = plain
	a := app.New(layout.Wrap(l), theme)
	a.TargetFPS = 60
	a.OnKey = func(k input.Key) bool {
		if k.Type != input.KeyRune {
			return false
		}
		l.m.Lock()
		defer l.m.Unlock()
		switch k.Rune {
		case 's':
			go feed(a, l)
		case 'j':
			l.m.Move(1, l.h-2)
		case 'k':
			l.m.Move(-1, l.h-2)
		}
		return true
	}
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

func feed(a *app.App, l *list) {
	// Invalidate draws at once, so faster feeds go through the frame clock.
	live := model.Rate() > a.TargetFPS
	if live {
		a.RequestLive()
	}
	model.Feed(func() {
		l.m.Lock()
		l.m.Step()
		l.m.Unlock()
		if !live {
			a.Invalidate()
		}
	})
	if live {
		a.DropLive()
		a.Invalidate()
	}
}

func digits(dst []byte, v uint32, width int, pad byte) []byte {
	n := len(dst)
	for range width {
		dst = append(dst, pad)
	}
	for i := n + width - 1; i >= n; i-- {
		dst[i] = byte('0' + v%10)
		if v /= 10; v == 0 {
			break
		}
	}
	return dst
}
