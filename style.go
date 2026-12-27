package yaktui

import (
	"strconv"
	"sync"
)

// Color is a terminal color. The zero value is the terminal's default.
type Color uint32

const (
	colorIndexed = 1 << 24
	colorRGB     = 2 << 24
)

// Indexed is a color of the 256-color palette. 0-15 follow the user's theme.
func Indexed(i uint8) Color { return colorIndexed | Color(i) }

// RGB is a 24-bit color.
func RGB(r, g, b uint8) Color {
	return colorRGB | Color(r)<<16 | Color(g)<<8 | Color(b)
}

// Attr is a set of text attributes.
type Attr uint8

const (
	Bold Attr = 1 << iota
	Dim
	Italic
	Underline
	Blink
	Reverse
	Strike
)

var attrCode = [...]byte{'1', '2', '3', '4', '5', '7', '9'} // by bit

// Style is how a cell looks. The zero value is the terminal's default.
type Style struct {
	Fg, Bg Color
	Attr   Attr
}

// plain reports whether a space looks the same as in the default style.
func (st Style) plain() bool {
	return st.Bg == 0 && st.Attr&(Underline|Blink|Reverse|Strike) == 0
}

// StyleID names a Style, so that a cell can hold it. The zero value is the
// terminal's default.
type StyleID uint32

// ID registers st and returns its ID, which is the same every time and good for
// every Screen. Styles are never freed, so do not make up endless new ones. It
// is safe for concurrent use, and fine for package variables:
//
//	var title = yaktui.Style{Fg: yaktui.Indexed(4), Attr: yaktui.Bold}.ID()
func (st Style) ID() StyleID {
	styles.RLock()
	id, ok := styles.ids[st]
	styles.RUnlock()
	if ok {
		return id
	}
	styles.Lock()
	defer styles.Unlock()
	if id, ok := styles.ids[st]; ok {
		return id
	}
	id = StyleID(len(styles.list))
	styles.list = append(styles.list, styleInfo{st, st.plain()})
	styles.ids[st] = id
	return id
}

type styleInfo struct {
	Style
	blank bool // Style.plain
}

// styles only ever grows, so a Screen can use a slice of it without the lock.
var styles = struct {
	sync.RWMutex
	list []styleInfo
	ids  map[Style]StyleID
}{list: []styleInfo{{blank: true}}, ids: map[Style]StyleID{{}: 0}}

// appendSGR appends the shortest sequence we know that turns from into to.
func appendSGR(dst []byte, from, to Style) []byte {
	if from == to {
		return dst
	}
	if to == (Style{}) {
		return append(dst, "\x1b[m"...)
	}
	dst = append(dst, "\x1b["...)
	if from.Attr&^to.Attr != 0 {
		// 22 clears both bold and dim, so attributes are only ever cleared
		// all together.
		dst = append(dst, "0;"...)
		from = Style{}
	}
	for add, i := to.Attr&^from.Attr, 0; add != 0; add, i = add>>1, i+1 {
		if add&1 != 0 {
			dst = append(dst, attrCode[i], ';')
		}
	}
	if from.Fg != to.Fg {
		dst = appendColor(dst, to.Fg, 30)
	}
	if from.Bg != to.Bg {
		dst = appendColor(dst, to.Bg, 40)
	}
	dst[len(dst)-1] = 'm' // replaces the last separator
	return dst
}

func appendColor(dst []byte, c Color, base int64) []byte {
	switch v := int64(c & 0xFFFFFF); {
	case c == 0:
		dst = strconv.AppendInt(dst, base+9, 10)
	case c&colorRGB != 0:
		dst = strconv.AppendInt(dst, base+8, 10)
		dst = append(dst, ";2;"...)
		dst = strconv.AppendInt(dst, v>>16, 10)
		dst = append(dst, ';')
		dst = strconv.AppendInt(dst, v>>8&0xFF, 10)
		dst = append(dst, ';')
		dst = strconv.AppendInt(dst, v&0xFF, 10)
	case v < 8:
		dst = strconv.AppendInt(dst, base+v, 10)
	case v < 16:
		dst = strconv.AppendInt(dst, base+60+v-8, 10)
	default:
		dst = strconv.AppendInt(dst, base+8, 10)
		dst = append(dst, ";5;"...)
		dst = strconv.AppendInt(dst, v, 10)
	}
	return append(dst, ';')
}
