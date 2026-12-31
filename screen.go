package yaktui

import (
	"bytes"
	"strconv"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
)

// Screen is a grid of cells and the encoder that turns its changes into
// terminal output. It does no I/O and is not safe for concurrent use.
type Screen struct {
	w, h  int
	back  []cell // what the program drew
	front []cell // what the terminal shows

	// Cells outside a row's [lo, hi) are equal in back and front.
	dirty    []span
	scroller scroller

	styles   []styleInfo // as much of the registry as was needed so far
	clusters clusters

	curX, curY int // wanted cursor, curX < 0 when hidden

	// Terminal state. x < 0 means the position is unknown.
	x, y  int
	pen   StyleID
	shown bool
	reset bool // the terminal's contents are unknown
}

type span struct{ lo, hi int }

// NewScreen returns a blank screen of w by h cells.
func NewScreen(w, h int) *Screen {
	s := &Screen{curX: -1}
	s.known(0)
	s.Resize(w, h)
	return s
}

// Size returns the width and height in cells.
func (s *Screen) Size() (w, h int) { return s.w, s.h }

// String returns the text that was drawn, one line per row, without styles and
// trailing spaces. It is for tests and for looking at a screen without a
// terminal.
func (s *Screen) String() string {
	var b []byte
	for y := range s.h {
		start := len(b)
		for _, c := range s.row(s.back, y) {
			if c.glyph != 0 {
				b = s.clusters.append(b, c.glyph)
			}
		}
		b = append(b[:start+len(bytes.TrimRight(b[start:], " "))], '\n')
	}
	return string(b)
}

// Resize changes the size. The screen becomes blank and is sent in full by the
// next frame.
func (s *Screen) Resize(w, h int) {
	s.w, s.h = max(w, 1), max(h, 1)
	s.back = make([]cell, s.w*s.h)
	s.front = make([]cell, s.w*s.h)
	s.dirty = make([]span, s.h)
	s.scroller.resize(s.w, s.h)
	fill(s.back, blank)
	s.Invalidate()
}

// Invalidate makes the next frame repaint everything, for when something else
// wrote to the terminal.
func (s *Screen) Invalidate() { s.reset = true }

// known makes sure that st is in s.styles. An ID that does not exist becomes the
// default.
func (s *Screen) known(st StyleID) StyleID {
	if int(st) < len(s.styles) {
		return st
	}
	styles.RLock()
	s.styles = styles.list
	styles.RUnlock()
	if int(st) < len(s.styles) {
		return st
	}
	return 0
}

// HideCursor hides the terminal's cursor. It starts out hidden.
func (s *Screen) HideCursor() { s.curX = -1 }

func fill(cells []cell, c cell) {
	for i := range cells {
		cells[i] = c
	}
}

func (s *Screen) touch(y, lo, hi int) {
	d := &s.dirty[y]
	if d.lo >= d.hi {
		*d = span{lo, hi}
		return
	}
	d.lo, d.hi = min(d.lo, lo), max(d.hi, hi)
}

// space is a space in a known style.
func (s *Screen) space(st StyleID) cell {
	if s.styles[st].blank {
		return blank
	}
	return cell{' ', uint32(st)}
}

// put stores c at x, keeping wide glyphs whole. row is row y of back. Spaces
// come from space, so that those that look like blank are blank.
func (s *Screen) put(row []cell, x, y int, c cell) {
	old := row[x]
	if old == c {
		return
	}
	if old.glyph == 0 && x > 0 && c.glyph != 0 && row[x-1].wide() {
		// The left half loses its right half.
		row[x-1] = s.space(row[x-1].styleID())
		s.touch(y, x-1, x)
	}
	if old.wide() && x+1 < s.w && row[x+1].glyph == 0 {
		row[x+1] = s.space(old.styleID())
		s.touch(y, x+1, x+2)
	}
	row[x] = c
	s.touch(y, x, x+1)
}

// text draws text from x to the right, as far as it is in [lo, hi), and returns
// the column after it.
func (s *Screen) text(x, lo, hi, y int, text string, st StyleID) int {
	if hi = min(hi, s.w); y < 0 || y >= s.h {
		return x
	}
	st = s.known(st)
	row := s.row(s.back, y)
	space := s.space(st)
	for i := 0; i < len(text) && x < hi; {
		// ASCII not followed by a possible combining mark is its own cluster.
		// Control characters always are.
		if b := text[i]; b < utf8.RuneSelf && (i+1 == len(text) || text[i+1] < utf8.RuneSelf || control(b)) {
			c := cell{uint32(b), uint32(st)}
			if b <= ' ' || b == 0x7F {
				c = space
			}
			if x >= lo && row[x] != c {
				s.put(row, x, y, c)
			}
			x++
			i++
			continue
		}
		g := displaywidth.StringGraphemes(text[i:])
		if !g.Next() {
			return x
		}
		i += len(g.Value())
		x = s.cluster(row, x, lo, hi, y, g.Value(), g.Width(), st)
	}
	return x
}

func control(b byte) bool { return b < ' ' || b == 0x7F }

func (s *Screen) cluster(row []cell, x, lo, hi, y int, cl string, w int, st StyleID) int {
	if r, n := utf8.DecodeRuneInString(cl); w <= 0 {
		return x // nothing visible, e.g. a lone combining mark or control
	} else if r == utf8.RuneError && n <= 1 {
		cl, w = "\uFFFD", 1
	}
	space := s.space(st)
	if x < lo || w > 2 || x+w > hi {
		// Half a glyph cannot be drawn.
		for end := min(x+w, hi); x < end; x++ {
			if x >= lo {
				s.put(row, x, y, space)
			}
		}
		return x
	}
	c := cell{s.clusters.pack(cl), uint32(st)}
	if w == 1 {
		s.put(row, x, y, c)
		return x + 1
	}
	c.style |= wideBit
	right := cell{0, uint32(st)}
	if row[x] != c || row[x+1] != right {
		s.put(row, x, y, space)
		s.put(row, x+1, y, space)
		row[x], row[x+1] = c, right
		s.touch(y, x, x+2)
	}
	return x + 2
}

// char draws one printable ASCII character.
func (s *Screen) char(x, y int, b byte, st StyleID) {
	if x >= s.w || y >= s.h {
		return
	}
	st = s.known(st)
	c := cell{uint32(b), uint32(st)}
	if b == ' ' {
		c = s.space(st)
	}
	if row := s.row(s.back, y); row[x] != c {
		s.put(row, x, y, c)
	}
}

// fill draws spaces from x to end.
func (s *Screen) fill(x, end, y int, st StyleID) {
	if y < 0 || y >= s.h {
		return
	}
	space := s.space(s.known(st))
	row := s.row(s.back, y)
	for end = min(end, s.w); x < end; x++ {
		if row[x] != space {
			s.put(row, x, y, space)
		}
	}
}

const (
	syncBegin = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"

	// Frames up to this size reach the terminal in one piece anyway.
	syncMin = 512
)

// AppendFrame appends the output that brings the terminal up to date and
// assumes that all of it gets there. It appends nothing if nothing changed.
func (s *Screen) AppendFrame(dst []byte) []byte {
	start := len(dst)
	dst = append(dst, syncBegin...)
	body := len(dst)

	if s.reset {
		s.reset = false
		fill(s.front, blank)
		for y := range s.dirty {
			s.dirty[y] = span{0, s.w}
		}
		dst = append(dst, "\x1b[?25l\x1b[r\x1b[m\x1b[H\x1b[2J"...)
		s.x, s.y, s.pen, s.shown = 0, 0, 0, false
	} else {
		dst = s.appendScroll(dst)
	}
	for y := range s.dirty {
		if d := s.dirty[y]; d.lo < d.hi {
			dst = s.appendRow(dst, y, d)
			s.dirty[y] = span{}
		}
	}

	if s.curX >= 0 {
		dst = s.appendMove(dst, s.curX, s.curY)
		if !s.shown {
			dst = append(dst, "\x1b[?25h"...)
		}
	} else if s.shown {
		dst = append(dst, "\x1b[?25l"...)
	}
	s.shown = s.curX >= 0

	switch n := len(dst) - body; {
	case n == 0:
		return dst[:start]
	case n <= syncMin:
		copy(dst[start:], dst[body:])
		return dst[:start+n]
	}
	return append(dst, syncEnd...)
}

func (s *Screen) appendRow(dst []byte, y int, d span) []byte {
	back, front := s.row(s.back, y), s.row(s.front, y)

	// Blank from end on: worth an erase if it saves printing spaces.
	end := s.w
	for end > d.lo && back[end-1] == blank {
		end--
	}
	erase := false
	for x, n := max(end, d.lo), 0; x < d.hi; x++ {
		if front[x] != blank {
			if n++; n > 3 {
				erase = true
				break
			}
		}
	}
	hi := d.hi
	if erase {
		hi = min(hi, end)
	}

	for x := d.lo; x < hi; x++ {
		c := back[x]
		if c == front[x] {
			continue
		}
		if c.glyph == 0 && x > 0 {
			x-- // printed with its left half
			c = back[x]
		}
		dst = s.appendGap(dst, back, x, y)
		if c != blank || !s.styles[s.pen].blank {
			dst = s.appendPen(dst, c.styleID())
		}
		dst = s.clusters.append(dst, c.glyph)
		front[x] = c
		s.x = x + 1
		if c.wide() {
			x++
			front[x] = back[x]
			s.x++
		}
		// Terminals disagree on the width of clusters, and on where the
		// cursor is after the last column.
		if byte(c.glyph) == clusterTag || s.x >= s.w {
			s.x = -1
		}
	}
	if erase {
		x := max(end, d.lo)
		dst = s.appendMove(dst, x, y)
		if !s.styles[s.pen].blank {
			dst = s.appendPen(dst, 0)
		}
		dst = append(dst, "\x1b[K"...)
		fill(front[x:], blank)
	}
	return dst
}

// appendGap moves to x, y, by printing what is there already if that is
// shorter than a cursor movement.
func (s *Screen) appendGap(dst []byte, row []cell, x, y int) []byte {
	if s.y == y && s.x >= 0 && s.x < x && x-s.x <= 3 {
		gap := row[s.x:x]
		for _, c := range gap {
			if c.glyph == 0 || c.glyph >= utf8.RuneSelf ||
				c.style != uint32(s.pen) && (c != blank || !s.styles[s.pen].blank) {
				return s.appendMove(dst, x, y)
			}
		}
		for _, c := range gap {
			dst = append(dst, byte(c.glyph))
		}
		s.x = x
		return dst
	}
	return s.appendMove(dst, x, y)
}

func (s *Screen) appendMove(dst []byte, x, y int) []byte {
	switch {
	case s.x == x && s.y == y:
		return dst
	case s.x < 0:
		dst = appendCUP(dst, x, y)
	case s.y == y && x == 0:
		dst = append(dst, '\r')
	case s.y == y && x > s.x:
		dst = appendCSI(dst, x-s.x, 'C')
	case s.y == y:
		dst = appendCSI(dst, s.x-x, 'D')
	case s.y+1 == y && x == 0:
		dst = append(dst, "\r\n"...)
	case s.x == x && y > s.y:
		dst = appendCSI(dst, y-s.y, 'B')
	case s.x == x:
		dst = appendCSI(dst, s.y-y, 'A')
	default:
		dst = appendCUP(dst, x, y)
	}
	s.x, s.y = x, y
	return dst
}

func (s *Screen) appendPen(dst []byte, st StyleID) []byte {
	if st == s.pen {
		return dst
	}
	dst = appendSGR(dst, s.styles[s.pen].Style, s.styles[st].Style)
	s.pen = st
	return dst
}

func appendCUP(dst []byte, x, y int) []byte {
	dst = append(dst, "\x1b["...)
	dst = strconv.AppendInt(dst, int64(y+1), 10)
	if x > 0 {
		dst = append(dst, ';')
		dst = strconv.AppendInt(dst, int64(x+1), 10)
	}
	return append(dst, 'H')
}

func appendCSI(dst []byte, n int, final byte) []byte {
	dst = append(dst, "\x1b["...)
	if n != 1 {
		dst = strconv.AppendInt(dst, int64(n), 10)
	}
	return append(dst, final)
}
