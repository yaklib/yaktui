package yaktui

import "unicode/utf8"

// cell is one terminal cell: 8 bytes and no pointers, so the GC never scans a
// screen and two cells compare as one integer.
//
// glyph holds a single code point as UTF-8, first byte lowest. Clusters of
// several code points are interned: the low byte is 0xFF, which never occurs
// in UTF-8, and the upper 24 bits index the screen's cluster table. Zero marks
// the right half of a wide glyph.
type cell struct {
	glyph uint32
	style uint32 // StyleID, plus wideBit on the left half of a wide glyph
}

const (
	wideBit    = 1 << 31
	clusterTag = 0xFF
	maxCluster = 1<<24 - 1
)

var blank = cell{glyph: ' '}

func (c cell) wide() bool { return c.style&wideBit != 0 }

func (c cell) styleID() StyleID { return StyleID(c.style &^ wideBit) }

// clusters interns grapheme clusters of several code points.
type clusters struct {
	text []string
	ids  map[string]uint32
}

func (t *clusters) pack(s string) uint32 {
	if r, n := utf8.DecodeRuneInString(s); n == len(s) {
		return packRune(r)
	}
	if id, ok := t.ids[s]; ok {
		return id
	}
	if len(t.text) > maxCluster {
		return packRune(utf8.RuneError)
	}
	if t.ids == nil {
		t.ids = make(map[string]uint32)
	}
	id := uint32(len(t.text))<<8 | clusterTag
	s = string([]byte(s)) // do not pin the caller's string
	t.text = append(t.text, s)
	t.ids[s] = id
	return id
}

func packRune(r rune) uint32 {
	var b [4]byte
	utf8.EncodeRune(b[:], r)
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func (t *clusters) append(dst []byte, g uint32) []byte {
	switch b := byte(g); {
	case b < 0x80:
		return append(dst, b)
	case b == clusterTag:
		return append(dst, t.text[g>>8]...)
	case b < 0xE0:
		return append(dst, b, byte(g>>8))
	case b < 0xF0:
		return append(dst, b, byte(g>>8), byte(g>>16))
	default:
		return append(dst, b, byte(g>>8), byte(g>>16), byte(g>>24))
	}
}
