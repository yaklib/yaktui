package yaktui

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"unsafe"
)

func TestCellSize(t *testing.T) {
	if n := unsafe.Sizeof(cell{}); n != 8 {
		t.Fatalf("cell is %d bytes", n)
	}
}

func frame(s *Screen) string { return string(s.AppendFrame(nil)) }

func TestFrames(t *testing.T) {
	s := NewScreen(20, 5)
	red := Style{Fg: Indexed(1)}.ID()
	frame(s)
	steps := []struct {
		name string
		do   func()
		want string
	}{
		{"nothing", func() {}, ""},
		{"text", func() { s.Region().SetString(0, 0, "hello", 0) }, "hello"},
		{"same text", func() { s.Region().SetString(0, 0, "hello", 0) }, ""},
		{"next line", func() { s.Region().SetString(0, 1, "x", red) }, "\r\n\x1b[31mx"},
		{"there and back", func() { s.Region().SetString(9, 3, "y", 0); s.Region().SetString(9, 3, " ", 0) }, ""},
		{"short gap is printed", func() { s.Region().SetString(0, 1, "abcdefgh", red) }, "\rabcdefgh"},
		{"gap", func() { s.Region().SetString(0, 1, "Abc", red); s.Region().SetString(3, 1, "D", red) }, "\rAbcD"},
		{"erase", func() { s.Region().Sub(0, 1, 20, 1).Fill(0) }, "\r\x1b[K"},
		{"wide", func() { s.Region().SetString(0, 0, "가", 0) }, "\x1b[A\x1b[m가"},
		{"half of wide", func() { s.Region().SetString(1, 0, "b", 0) }, "\r b"},
	}
	for _, st := range steps {
		st.do()
		if got := frame(s); got != st.want {
			t.Errorf("%s: got %q, want %q", st.name, got, st.want)
		}
	}
}

func TestScroll(t *testing.T) {
	const w, h = 40, 12
	draw := func(s *Screen, top int) string {
		s.Region().SetString(0, 0, "title", 0)
		for y := 1; y < h-1; y++ {
			s.Region().SetString(0, y, strings.Repeat(fmt.Sprintf("%06d", (top+y)*7919), 5), 0)
		}
		s.Region().SetString(0, h-1, "status", 0)
		return frame(s)
	}
	s := NewScreen(w, h)
	draw(s, 50)
	for _, c := range []struct {
		top  int
		want string
	}{{51, "\x1b[S"}, {54, "\x1b[3S"}, {52, "\x1b[2T"}} {
		if got := draw(s, c.top); !strings.Contains(got, c.want) || len(got) > 150 {
			t.Errorf("to %d: got %q, want %q and the new rows", c.top, got, c.want)
		}
	}
	if got := draw(s, 900); strings.Contains(got, "r") {
		t.Errorf("scrolled to unrelated rows: %q", got)
	}
}

// Rows that look moved, but where a scroll would only do damage.
func TestNoScroll(t *testing.T) {
	s := NewScreen(30, 6)
	long := strings.Repeat("x", 30)
	for y := range 6 {
		s.Region().SetString(0, y, long, 0)
	}
	s.Region().SetString(0, 0, "moved", 0)
	frame(s)
	s.Region().SetString(0, 0, long, 0)
	s.Region().SetString(0, 5, "moved"+strings.Repeat("y", 25), 0)
	s.Region().SetString(0, 4, strings.Repeat("z", 30), 0)
	if got := frame(s); strings.ContainsAny(got, "ST") {
		t.Errorf("got %q", got)
	}
}

func TestShortCluster(t *testing.T) {
	s := NewScreen(4, 1)
	s.Region().SetString(0, 0, "e\u0301", 0)
	if got := frame(s); !strings.Contains(got, "e\u0301") {
		t.Errorf("got %q", got)
	}
}

func TestNoAllocs(t *testing.T) {
	s := NewScreen(120, 40)
	st := Style{Fg: RGB(1, 2, 3), Attr: Bold}.ID()
	lines := [2]string{strings.Repeat("ab 가─", 17), strings.Repeat("ba 나│", 17)}
	var out []byte
	i := 0
	step := func() {
		for y := range 40 {
			s.Region().SetString((i+y)%7, y, lines[(i+y)&1], st) // scrolls and changes
		}
		top, rest := s.Region().SplitTop(3)
		_, rest = rest.SplitRight(20)
		top.Line(1, st).Text("tick ").Style(0).Int(i, 8, '0').Left("가나다라", 5).Right("ab", 6).Fixed(i*i, 2, 9).Fill()
		rest.Line(1, 0).Bytes(out[:min(len(out), 9)]).Fill()
		out = s.AppendFrame(out[:0])
		i++
	}
	step()
	step()
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Errorf("%v allocations per frame", n)
	}
}

func text(s *Screen, y int) string {
	var b []byte
	for _, c := range s.row(s.back, y) {
		if c.glyph != 0 {
			b = s.clusters.append(b, c.glyph)
		}
	}
	return string(b)
}

func TestRegionsKeepToThemselves(t *testing.T) {
	s := NewScreen(12, 5)
	all := s.Region()
	for y := range 5 {
		all.SetString(0, y, "............", 0)
	}
	mid := all.Sub(3, 1, 5, 3)
	mid.SetString(-2, 0, "abcdefghijkl", 0)
	mid.SetString(4, 1, "가", 0) // half of it would stick out
	mid.SetString(-1, 2, "가나다라", 0)
	mid.SetString(0, 3, "no", 0)
	mid.SetString(0, -1, "no", 0)
	mid.Line(3, 0).Text("no").Fill()
	mid.Line(-1, 0).Int(12345, 9, '0').Fill()
	all.Line(-1, 0).Text("no").Left("no", 5).Fill()
	for y, want := range []string{"............", "...cdefg....", "....... ....", "... 나다....", "............"} {
		if got := text(s, y); got != want {
			t.Errorf("row %d: got %q, want %q", y, got, want)
		}
	}
	if x, y, in := mid.Local(4, 3); x != 1 || y != 2 || !in {
		t.Errorf("Local: %d, %d, %v", x, y, in)
	}
	if _, _, in := mid.Local(8, 1); in {
		t.Error("Local: inside")
	}
	mid.Fill(0)
	s.Resize(4, 2)
	mid.Fill(0) // left over from before the resize
	mid.SetString(0, 0, "xyz", 0)
	mid.Line(1, 0).Int(7, 5, ' ').Fill()
}

func TestSplit(t *testing.T) {
	r := NewScreen(10, 8).Region()
	for _, n := range []int{-1, 0, 3, 8, 99} {
		k := max(min(n, 8), 0)
		top, a := r.SplitTop(n)
		bottom, b := r.SplitBottom(n)
		if top.H != k || a.H != 8-k || a.y != k || bottom.H != k || b.H != 8-k || bottom.y != 8-k {
			t.Errorf("%d: %+v %+v, %+v %+v", n, top, a, bottom, b)
		}
		left, c := r.SplitLeft(n)
		right, d := r.SplitRight(n)
		if k = max(min(n, 10), 0); left.W != k || c.x != k || right.W != k || right.x != 10-k || d.W != 10-k {
			t.Errorf("%d: %+v %+v, %+v %+v", n, left, c, right, d)
		}
	}
}

func TestLine(t *testing.T) {
	for _, c := range []struct {
		draw func(l Line) Line
		want string
	}{
		{func(l Line) Line { return l.Text("ab").Text("cd") }, "abcd      "},
		{func(l Line) Line { return l.Left("ab", 4).Text("|") }, "ab  |     "},
		{func(l Line) Line { return l.Right("ab", 4).Text("|") }, "  ab|     "},
		{func(l Line) Line { return l.Left("abcdef", 4).Text("|") }, "abc…|     "},
		{func(l Line) Line { return l.Right("abcdef", 4).Text("|") }, "abc…|     "},
		{func(l Line) Line { return l.Left("가나다", 6).Text("|") }, "가나다|   "},
		{func(l Line) Line { return l.Left("가나다", 4).Text("|") }, "가 …|     "},
		{func(l Line) Line { return l.Right("가", 5).Text("|") }, "   가|    "},
		{func(l Line) Line { return l.Left("ab", 0).Right("ab", -1).Text("|") }, "|         "},
		{func(l Line) Line { return l.Left("0123456789abc", 20) }, "0123456789"},
		{func(l Line) Line { return l.Int(42, 5, ' ').Int(7, 3, '0') }, "   42007  "},
		{func(l Line) Line { return l.Int(-42, 5, ' ').Int(-7, 3, '0') }, "  -42-07  "},
		{func(l Line) Line { return l.Int(1234, 2, ' ').Int(0, 0, ' ') }, "12340     "},
		{func(l Line) Line { return l.Int(math.MinInt, 0, ' ') }, "-922337203"},
		{func(l Line) Line { return l.Fixed(12345, 2, 8).Text("|") }, "  123.45| "},
		{func(l Line) Line { return l.Fixed(-5, 2, 6).Fixed(0, 1, 4) }, " -0.05 0.0"},
		{func(l Line) Line { return l.Fixed(100, 2, 0).Fixed(42, 0, 4) }, "1.00  42  "},
		{func(l Line) Line { return l.Fixed(7, -1, 2).Fixed(1234, 3, 2) }, " 71.234   "},
		{func(l Line) Line { return l.Fixed(math.MinInt, 19, 0) }, "-0.9223372"},
		{func(l Line) Line { return l.Fixed(math.MinInt, 99, 0) }, "-0.9223372"},
	} {
		s := NewScreen(10, 1)
		s.Region().SetString(0, 0, "##########", 0)
		c.draw(s.Region().Line(0, 0)).Fill()
		if got := text(s, 0); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestString(t *testing.T) {
	s := NewScreen(8, 3)
	s.Region().SetString(1, 0, "가e\u0301 b", 0)
	s.Region().SetString(0, 2, "12345678", 0)
	if got, want := s.String(), " 가e\u0301 b\n\n12345678\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWidthIsWhatIsDrawn(t *testing.T) {
	// Not covered: UTF-8 cut short right before a control character.
	parts := []string{"a", " ", "\t", "\r", "\n", "\x1b", "\x7f", "가", "é", "e\u0301", "\u0301", "\u200d", "\u0085", "👨\u200d👩", "❤\ufe0f", "🇰", "\xff"}
	s := NewScreen(100, 1)
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		text := ""
		for range rnd.IntN(8) {
			text += parts[rnd.IntN(len(parts))]
		}
		if got, want := s.Region().SetString(0, 0, text, 0), Width(text); got != want {
			t.Fatalf("%q: drew %d cells, Width is %d", text, got, want)
		}
	}
}

func TestStyleIDs(t *testing.T) {
	st := Style{Fg: RGB(9, 8, 7)}
	a := NewScreen(3, 1)
	id := st.ID() // newer than the screen
	a.Region().SetString(0, 0, "x", id)
	a.Region().SetString(1, 0, "y", 1<<30) // does not exist
	if got := frame(a); id != st.ID() || !strings.Contains(got, "\x1b[38;2;9;8;7mx\x1b[my") {
		t.Errorf("got %q", got)
	}
}

func TestIs(t *testing.T) {
	q := Event{Kind: EventKey, Rune: 'q'}
	ctrlQ := Event{Kind: EventKey, Rune: 'q', Mod: Ctrl}
	if !q.Is('q') || ctrlQ.Is('q') || !ctrlQ.IsCtrl('q') || q.IsCtrl('q') || (Event{Kind: EventWake}).Is(0) {
		t.Error("Is and IsCtrl have to look at modifiers and the kind of event")
	}
}

func decode(p *parser, in string, final bool) (evs []string, rest int) {
	b := []byte(in)
	for len(b) > 0 {
		ev, n := p.next(b, final)
		if n == 0 {
			break
		}
		b = b[n:]
		if ev.Kind != 0 {
			evs = append(evs, fmt.Sprintf("%d k%d r%q m%d b%d %v %v %d,%d %q", ev.Kind, ev.Key, ev.Rune, ev.Mod, ev.Button, ev.Press, ev.Motion, ev.X, ev.Y, ev.Text))
		}
	}
	return evs, len(b)
}

func TestInput(t *testing.T) {
	for _, c := range []struct {
		in   string
		want Event
	}{
		{"a", Event{Kind: EventKey, Rune: 'a'}},
		{"가", Event{Kind: EventKey, Rune: '가'}},
		{"\x03", Event{Kind: EventKey, Rune: 'c', Mod: Ctrl}},
		{"\x1b", Event{Kind: EventKey, Key: KeyEscape}},
		{"\x1bx", Event{Kind: EventKey, Rune: 'x', Mod: Alt}},
		{"\x1b[A", Event{Kind: EventKey, Key: KeyUp}},
		{"\x1bOP", Event{Kind: EventKey, Key: KeyF1}},
		{"\x1b[1;5C", Event{Kind: EventKey, Key: KeyRight, Mod: Ctrl}},
		{"\x1b[3~", Event{Kind: EventKey, Key: KeyDelete}},
		{"\x1b[27u", Event{Kind: EventKey, Key: KeyEscape}},
		{"\x1b[99;5u", Event{Kind: EventKey, Rune: 'c', Mod: Ctrl}},
		{"\x1b[<0;3;4M", Event{Kind: EventMouse, Button: ButtonLeft, Press: true, X: 2, Y: 3}},
		{"\x1b[<65;1;1M", Event{Kind: EventMouse, Button: WheelDown, Press: true}},
		{"\x1b[?2026;2$y\x1b]11;rgb:0/0/0\x1b\\q", Event{Kind: EventKey, Rune: 'q'}},
	} {
		var p parser
		b := []byte(c.in)
		var ev Event
		for len(b) > 0 {
			var n int
			if ev, n = p.next(b, true); n == 0 {
				t.Fatalf("%q: stuck", c.in)
			}
			b = b[n:]
		}
		if fmt.Sprint(ev) != fmt.Sprint(c.want) {
			t.Errorf("%q: got %+v, want %+v", c.in, ev, c.want)
		}
	}
}

func TestLoneEscapeWaits(t *testing.T) {
	var p parser
	for _, in := range []string{"\x1b", "\x1b[", "\x1b[1;5", "\x1bO", "\x1b]11;", "\xea\xb0"} {
		if _, n := p.next([]byte(in), false); n != 0 {
			t.Errorf("%q was not held back", in)
		}
	}
}

func TestPasteInPieces(t *testing.T) {
	in := "\x1b[200~hi\r\x1b[A there\x1b[201~z"
	for cut := range len(in) {
		var p parser
		var text string
		var buf []byte
		var last Event
		for _, piece := range []string{in[:cut], in[cut:]} {
			buf = append(buf, piece...)
			for {
				ev, n := p.next(buf, false)
				if n == 0 {
					break
				}
				text += string(ev.Text)
				buf = buf[n:]
				last = ev
			}
		}
		if text != "hi\r\x1b[A there" || last.Rune != 'z' {
			t.Errorf("cut at %d: got %q, then %+v", cut, text, last)
		}
	}
}

// Whatever comes in, the parser makes progress once input has stopped.
func FuzzInput(f *testing.F) {
	f.Add([]byte("\x1b[1;5C\x1b[200~x\x1b[201~\x1b]0;"))
	f.Fuzz(func(t *testing.T, b []byte) {
		var p parser
		for len(b) > 0 {
			_, n := p.next(b, true)
			if n > len(b) || n == 0 && !p.pasting {
				t.Fatalf("took %d of %q", n, b)
			}
			if n == 0 {
				return
			}
			b = b[n:]
		}
	})
}

func BenchmarkFrame(b *testing.B) {
	for _, c := range []struct {
		name string
		rows int
	}{{"unchanged", 0}, {"5cells", 1}, {"full", 40}, {"scroll", 41}} {
		b.Run(c.name, func(b *testing.B) {
			s := NewScreen(120, 40)
			lines := [2]string{strings.Repeat("abcdef", 20), strings.Repeat("ghijkl", 20)}
			var many []string
			for i := range 100 {
				many = append(many, strings.Repeat(fmt.Sprintf("%06d", i*7919), 20))
			}
			for y := range 40 {
				s.Region().SetString(0, y, lines[0], 0)
			}
			out := s.AppendFrame(nil)
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				i++
				for y := range 40 {
					if c.rows == 41 {
						s.Region().SetString(0, y, many[(i+y)%len(many)], 0)
					} else if l := lines[i&1]; c.rows == 40 {
						s.Region().SetString(0, y, l, 0)
					} else {
						s.Region().SetString(0, y, lines[0], 0)
						if y < c.rows {
							s.Region().SetString(50, y, l[:5], 0)
						}
					}
				}
				out = s.AppendFrame(out[:0])
			}
			b.ReportMetric(float64(len(out)), "B/frame")
		})
	}
}
