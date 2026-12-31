package yaktui

import (
	"unicode/utf8"
	"unsafe"

	"github.com/clipperhouse/displaywidth"
)

// Region is a rectangle of a Screen to draw in. Coordinates are relative to its
// top left corner, and nothing is drawn outside of it. It is a small value: get
// new ones for every frame rather than keep them across a resize.
type Region struct {
	W, H int

	s    *Screen
	x, y int
}

// Region returns the whole screen.
func (s *Screen) Region() Region { return Region{W: s.w, H: s.h, s: s} }

// Sub returns the part of r that is inside the given rectangle.
func (r Region) Sub(x, y, w, h int) Region {
	x0, x1 := max(x, 0), min(x+w, r.W)
	y0, y1 := max(y, 0), min(y+h, r.H)
	return Region{W: max(x1-x0, 0), H: max(y1-y0, 0), s: r.s, x: r.x + x0, y: r.y + y0}
}

// SplitTop cuts n rows off the top.
func (r Region) SplitTop(n int) (top, rest Region) {
	n = max(min(n, r.H), 0)
	return r.Sub(0, 0, r.W, n), r.Sub(0, n, r.W, r.H-n)
}

// SplitBottom cuts n rows off the bottom.
func (r Region) SplitBottom(n int) (bottom, rest Region) {
	rest, bottom = r.SplitTop(r.H - n)
	return bottom, rest
}

// SplitLeft cuts n columns off the left.
func (r Region) SplitLeft(n int) (left, rest Region) {
	n = max(min(n, r.W), 0)
	return r.Sub(0, 0, n, r.H), r.Sub(n, 0, r.W-n, r.H)
}

// SplitRight cuts n columns off the right.
func (r Region) SplitRight(n int) (right, rest Region) {
	rest, right = r.SplitLeft(r.W - n)
	return right, rest
}

// Local converts screen coordinates, such as those of a mouse event, and
// reports whether they are inside r.
func (r Region) Local(x, y int) (lx, ly int, inside bool) {
	lx, ly = x-r.x, y-r.y
	return lx, ly, lx >= 0 && ly >= 0 && lx < r.W && ly < r.H
}

// Fill blanks r in the given style.
func (r Region) Fill(st StyleID) {
	for y := range r.H {
		r.s.fill(r.x, r.x+r.W, r.y+y, st)
	}
}

// SetString draws text from x, y to the right and returns the column after it.
// Control characters become spaces. To fill whole rows, Line is easier.
func (r Region) SetString(x, y int, text string, st StyleID) int {
	if y < 0 || y >= r.H {
		return x
	}
	return r.s.text(r.x+x, r.x, r.x+r.W, r.y+y, text, st) - r.x
}

// ShowCursor puts the terminal's cursor at x, y, or hides it if that is outside
// of r.
func (r Region) ShowCursor(x, y int) {
	if x < 0 || y < 0 || x >= r.W || y >= r.H {
		r.s.HideCursor()
		return
	}
	r.s.curX, r.s.curY = r.x+x, r.y+y
}

// Line writes a row of a Region from left to right. Each method returns the
// Line after what it wrote:
//
//	r.Line(y, text).Text("BTC ").Style(green).Int(price, 10, ' ').Fill()
//
// Without Fill at the end, the rest of the row keeps what was there.
type Line struct {
	s           *Screen
	x, end, y   int
	base, style StyleID
}

// Line starts row y in the given style.
func (r Region) Line(y int, st StyleID) Line {
	l := Line{s: r.s, x: r.x, end: r.x + r.W, y: r.y + y, base: st, style: st}
	if y < 0 || y >= r.H {
		l.end = l.x
	}
	return l
}

// Style changes the style of what follows, except for Fill.
func (l Line) Style(st StyleID) Line {
	l.style = st
	return l
}

// Text writes text.
func (l Line) Text(text string) Line {
	l.x = l.s.text(l.x, l.x, l.end, l.y, text, l.style)
	return l
}

// Bytes is Text for a byte slice, such as one from strconv.AppendFloat. It does
// not keep text.
func (l Line) Bytes(text []byte) Line {
	return l.Text(unsafe.String(unsafe.SliceData(text), len(text)))
}

// Left writes text into a column of width cells, at its left. Text that does
// not fit is cut and ends in "…".
func (l Line) Left(text string, width int) Line {
	to := min(l.x+max(width, 0), l.end)
	if Width(text) > width {
		l.cut(text, width)
	} else {
		l.s.fill(l.Text(text).x, to, l.y, l.style)
	}
	l.x = to
	return l
}

// Right is Left with text at the right of the column.
func (l Line) Right(text string, width int) Line {
	w := Width(text)
	if w >= width {
		return l.Left(text, width)
	}
	to := min(l.x+width-w, l.end)
	l.s.fill(l.x, to, l.y, l.style)
	l.x = to
	return l.Text(text)
}

func (l Line) cut(text string, width int) {
	if width <= 0 {
		return
	}
	full := l.end
	l.end = min(l.x+width-1, full)
	to := l.end
	l.x = l.Text(text).x
	l.s.fill(l.x, to, l.y, l.style)
	l.x, l.end = to, full
	l.Text("…")
}

// Int writes v, padded on the left with pad, a space or '0', to width cells.
func (l Line) Int(v, width int, pad byte) Line {
	var digits [20]byte
	i := len(digits)
	u := uint64(v)
	if v < 0 {
		u = -u
	}
	for {
		i--
		digits[i] = byte('0' + u%10)
		if u /= 10; u == 0 {
			break
		}
	}
	fill := width - (len(digits) - i)
	if v < 0 {
		fill--
	}
	if v < 0 && pad == '0' {
		l = l.char('-')
	}
	for ; fill > 0; fill-- {
		l = l.char(pad)
	}
	if v < 0 && pad != '0' {
		l = l.char('-')
	}
	for _, d := range digits[i:] {
		l = l.char(d)
	}
	return l
}

// Fixed writes v with its last digits after a decimal point, at the right of a
// column of width cells: Fixed(12345, 2, 10) is "    123.45".
func (l Line) Fixed(v, decimals, width int) Line {
	decimals = max(min(decimals, 19), 0)
	var text [22]byte // 20 digits, a point and a sign
	i := len(text)
	u := uint64(v)
	if v < 0 {
		u = -u
	}
	for n := 0; n <= decimals || u > 0; n++ {
		if n == decimals && n > 0 {
			i--
			text[i] = '.'
		}
		i--
		text[i] = byte('0' + u%10)
		u /= 10
	}
	if v < 0 {
		i--
		text[i] = '-'
	}
	for fill := width - (len(text) - i); fill > 0; fill-- {
		l = l.char(' ')
	}
	for _, b := range text[i:] {
		l = l.char(b)
	}
	return l
}

// char writes one ASCII character.
func (l Line) char(b byte) Line {
	if l.x < l.end {
		l.s.char(l.x, l.y, b, l.style)
		l.x++
	}
	return l
}

// Fill blanks the rest of the row, in the style that the Line started with.
func (l Line) Fill() { l.s.fill(l.x, l.end, l.y, l.base) }

// Width returns how many cells text takes.
func Width(text string) int {
	n, start, ascii := 0, 0, true
	for i := range len(text) {
		if text[i] >= utf8.RuneSelf {
			ascii = false
		} else if control(text[i]) {
			n += width(text[start:i], ascii) + 1 // drawn as a space
			start, ascii = i+1, true
		}
	}
	return n + width(text[start:], ascii)
}

func width(text string, ascii bool) int {
	if ascii {
		return len(text)
	}
	return displaywidth.String(text)
}
