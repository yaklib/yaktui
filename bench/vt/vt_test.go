// Package vt checks yaktui's output against a terminal emulator.
package vt

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/yaklib/yaktui"
)

const w, h = 24, 9

var words = []string{"a", "hello", " ", "     ", "가나다", "─│┌", "x가y", "👩‍👩‍👧", "e\u0301", "🇰🇷", "漢", "                        "}

func dump(e *cvt.Emulator) (rows [h]string) {
	hex := func(c color.Color) string {
		if c == nil {
			return "-"
		}
		r, g, b, _ := c.RGBA()
		return fmt.Sprintf("%02x%02x%02x", r>>8, g>>8, b>>8)
	}
	for y := range h {
		for x := range w {
			c := e.CellAt(x, y)
			if c == nil || c.Width == 0 {
				rows[y] += "<"
				continue
			}
			s := c.Content
			if s == "" {
				s = " "
			}
			if s == " " && c.Style.Bg == nil && c.Style.Underline == 0 && c.Style.Attrs&uv.AttrReverse == 0 {
				rows[y] += "[ ]" // other styles cannot be seen on it
				continue
			}
			rows[y] += fmt.Sprintf("[%s %s %s %d %d]", s, hex(c.Style.Fg), hex(c.Style.Bg), c.Style.Attrs, c.Style.Underline)
		}
	}
	return rows
}

var (
	scrollSeq = regexp.MustCompile(`\x1b\[\d*[ST]`)
	scrolls   atomic.Int64
)

// A screen updated in steps must look like one repainted from scratch.
func TestRandomFrames(t *testing.T) {
	t.Cleanup(func() {
		if n := scrolls.Load(); n < 100 {
			t.Errorf("only %d frames scrolled", n)
		} else {
			t.Logf("%d frames scrolled", n)
		}
	})
	for seed := range uint64(300) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			randomFrames(t, seed)
		})
	}
}

func randomFrames(t *testing.T, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 1))
	steps, whole := yaktui.NewScreen(w, h), yaktui.NewScreen(w, h)
	var styles []yaktui.StyleID
	for _, st := range []yaktui.Style{
		{},
		{Fg: yaktui.RGB(1, 2, 3)},
		{Bg: yaktui.Indexed(4), Attr: yaktui.Bold},
		{Bg: yaktui.Indexed(200), Fg: yaktui.Indexed(9), Attr: yaktui.Bold | yaktui.Underline},
		{Attr: yaktui.Dim | yaktui.Reverse},
	} {
		styles = append(styles, st.ID())
	}
	// What was drawn in each row, to move it.
	var rows [h][]func(s *yaktui.Screen, y int)
	live := cvt.NewEmulator(w, h)
	var log []string
	do := func(name string, f func(*yaktui.Screen)) {
		f(steps)
		f(whole)
		log = append(log, name)
	}
	for step := range 40 {
		for range 1 + r.IntN(5) {
			x, y, st := r.IntN(w+4)-3, r.IntN(h), styles[r.IntN(len(styles))]
			switch r.IntN(8) {
			case 0:
				top := r.IntN(h)
				bottom, n := top+1+r.IntN(h-top), r.IntN(7)-3
				old := rows
				for y := top; y < bottom; y++ {
					rows[y] = nil
					if y+n >= top && y+n < bottom {
						rows[y] = old[y+n]
					}
				}
				do(fmt.Sprintf("move rows %d to %d by %d", top, bottom, n), func(s *yaktui.Screen) {
					for y := top; y < bottom; y++ {
						s.Region().Sub(0, y, w, 1).Fill(0)
						for _, f := range rows[y] {
							f(s, y)
						}
					}
				})
			case 1:
				cw, ch := r.IntN(w), r.IntN(4)
				do(fmt.Sprintf("Fill(%d, %d, %d, %d, %d)", x, y, cw, ch, st), func(s *yaktui.Screen) { s.Region().Sub(x, y, cw, ch).Fill(st) })
				for y := y; y < min(y+ch, h); y++ {
					rows[y] = append(rows[y][:len(rows[y]):len(rows[y])], func(s *yaktui.Screen, y int) { s.Region().Sub(x, y, cw, 1).Fill(st) })
				}
			case 2:
				do(fmt.Sprintf("Fill(0, %d, w, 1, 0)", y), func(s *yaktui.Screen) { s.Region().Sub(0, y, w, 1).Fill(0) })
				rows[y] = nil
			default:
				word := words[r.IntN(len(words))]
				do(fmt.Sprintf("SetString(%d, %d, %q, %d)", x, y, word, st), func(s *yaktui.Screen) { s.Region().SetString(x, y, word, st) })
				rows[y] = append(rows[y][:len(rows[y]):len(rows[y])], func(s *yaktui.Screen, y int) { s.Region().SetString(x, y, word, st) })
			}
		}
		out := steps.AppendFrame(nil)
		live.Write(out)
		if scrollSeq.Match(out) {
			scrolls.Add(1)
		}
		log = append(log, fmt.Sprintf("-- %q", out))

		fresh := cvt.NewEmulator(w, h)
		whole.Invalidate()
		fresh.Write(whole.AppendFrame(nil))
		got, want := dump(live), dump(fresh)
		for y := range h {
			if got[y] != want[y] {
				t.Fatalf("step %d row %d:\n got %s\nwant %s\n%s", step, y, got[y], want[y], strings.Join(log[max(0, len(log)-14):], "\n"))
			}
		}
	}
}
