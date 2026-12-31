package yaktui

import (
	"bytes"
	"unicode/utf8"
)

// EventKind tells which fields of an Event are set.
type EventKind uint8

const (
	EventKey    EventKind = iota + 1 // Key, Rune, Mod
	EventMouse                       // Button, Press, Motion, X, Y, Mod
	EventPaste                       // Text, Final
	EventFocus                       // Press is whether the terminal has focus
	EventResize                      // Screen.Region has the new size
	EventWake                        // Term.Wake was called
	EventQuit                        // the process was asked to terminate
)

// Event is something that happened. It is a plain value; see EventKind for the
// fields that apply.
type Event struct {
	Kind   EventKind
	Key    Key
	Mod    Mod
	Button Button
	Press  bool // false for a release
	Motion bool // the mouse moved
	Final  bool // last piece of a paste
	Rune   rune // for KeyRune
	X, Y   int
	Text   []byte // valid until the next Wait, WaitUntil or Poll
}

// Is reports whether ev is the character r without Ctrl, Alt or Super. Comparing
// Rune alone would also match those.
func (ev Event) Is(r rune) bool {
	return ev.Kind == EventKey && ev.Key == KeyRune && ev.Rune == r && ev.Mod&^Shift == 0
}

// IsCtrl reports whether ev is Ctrl and the character r.
func (ev Event) IsCtrl(r rune) bool {
	return ev.Kind == EventKey && ev.Key == KeyRune && ev.Rune == r && ev.Mod == Ctrl
}

// Key is a key that has no character. Characters are KeyRune.
type Key uint8

const (
	KeyRune Key = iota
	KeyEnter
	KeyTab
	KeyBackspace
	KeyEscape
	KeyUp
	KeyDown
	KeyRight
	KeyLeft
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyInsert
	KeyDelete
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
)

// Mod is a set of modifier keys.
type Mod uint8

const (
	Shift Mod = 1 << iota
	Alt
	Ctrl
	Super
)

// Button is a mouse button.
type Button uint8

const (
	ButtonNone Button = iota
	ButtonLeft
	ButtonMiddle
	ButtonRight
	WheelUp
	WheelDown
	WheelLeft
	WheelRight
)

const maxSequence = 256 // longer ones are garbage

var pasteEnd = []byte("\x1b[201~")

type parser struct{ pasting bool }

// next decodes the first event of b and returns how many bytes it took. n is 0
// if b is incomplete. An event without a Kind is input to ignore. final says
// that no more input is about to come, so a lone ESC is the Escape key.
func (p *parser) next(b []byte, final bool) (ev Event, n int) {
	if len(b) == 0 {
		return ev, 0
	}
	if p.pasting {
		if i := bytes.Index(b, pasteEnd); i >= 0 {
			p.pasting = false
			return Event{Kind: EventPaste, Text: b[:i], Final: true}, i + len(pasteEnd)
		}
		// Hold back what may be the start of the end marker.
		if n = len(b) - len(pasteEnd) + 1; n <= 0 {
			return ev, 0
		}
		return Event{Kind: EventPaste, Text: b[:n]}, n
	}

	if b[0] != 0x1b {
		return char(b, final)
	}
	if len(b) == 1 {
		if final {
			return Event{Kind: EventKey, Key: KeyEscape}, 1
		}
		return ev, 0
	}
	switch b[1] {
	case '[':
		return p.csi(b, final)
	case 'O':
		if len(b) == 2 {
			break
		}
		if k := letterKey(b[2]); k != 0 {
			return Event{Kind: EventKey, Key: k}, 3
		}
		return ev, 3
	case ']', 'P', '_', '^': // a reply, up to BEL or ST
		for i := 2; i < len(b); i++ {
			if b[i] == 0x07 {
				return ev, i + 1
			}
			if b[i] == '\\' && b[i-1] == 0x1b {
				return ev, i + 1
			}
		}
		if len(b) > 2 && !final {
			return ev, 0
		}
	case 0x1b:
		return Event{Kind: EventKey, Key: KeyEscape}, 1
	}
	if len(b) == 2 && !final && (b[1] == 'O' || b[1] == ']' || b[1] == 'P' || b[1] == '_' || b[1] == '^') {
		return ev, 0
	}
	if ev, n = char(b[1:], final); n == 0 {
		return ev, 0
	}
	ev.Mod |= Alt
	return ev, n + 1
}

func char(b []byte, final bool) (Event, int) {
	ev := Event{Kind: EventKey}
	switch c := b[0]; {
	case c == '\r':
		ev.Key = KeyEnter
	case c == '\t':
		ev.Key = KeyTab
	case c == 0x7F, c == 0x08:
		ev.Key = KeyBackspace
	case c == 0:
		ev.Rune, ev.Mod = ' ', Ctrl
	case c < 0x1b:
		ev.Rune, ev.Mod = rune(c)+'a'-1, Ctrl
	case c < ' ':
		ev.Rune, ev.Mod = rune(c)+'@', Ctrl
	case c < utf8.RuneSelf:
		ev.Rune = rune(c)
	default:
		if !final && !utf8.FullRune(b) {
			return Event{}, 0
		}
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n <= 1 {
			return Event{}, 1
		}
		ev.Rune = r
		return ev, n
	}
	return ev, 1
}

func (p *parser) csi(b []byte, final bool) (ev Event, n int) {
	i := 2
	for i < len(b) && b[i] >= 0x20 && b[i] < 0x40 {
		i++
	}
	if i == len(b) {
		if final && i == 2 {
			return Event{Kind: EventKey, Rune: '[', Mod: Alt}, 2
		}
		if final || i > maxSequence {
			return ev, i
		}
		return ev, 0
	}
	n = i + 1
	args, cmd := b[2:i], b[i]

	if len(args) > 0 && args[0] == '<' && (cmd == 'M' || cmd == 'm') {
		return mouse(args[1:], cmd == 'M'), n
	}
	if len(args) > 0 && args[0] > ';' {
		return ev, n // a reply to a query
	}
	a, count := params(args)
	ev.Kind = EventKey
	if count > 1 && a[1] > 0 {
		m := a[1] - 1
		ev.Mod = Mod(m & 0xF)
	}
	switch cmd {
	case 'I', 'O':
		return Event{Kind: EventFocus, Press: cmd == 'I'}, n
	case 'Z':
		ev.Key, ev.Mod = KeyTab, Shift
		return ev, n
	case 'u':
		return kittyKey(ev, a[0]), n
	case '~':
		if a[0] == 200 {
			p.pasting = true
			return Event{}, n
		}
		ev.Key = tildeKey(a[0])
	default:
		ev.Key = letterKey(cmd)
	}
	if ev.Key == 0 {
		return Event{}, n
	}
	return ev, n
}

// params splits "1;2:3;4" into the leading numbers of its fields.
func params(b []byte) (a [4]int, count int) {
	sub := false
	count = 1
	for _, c := range b {
		switch {
		case c == ';':
			count, sub = count+1, false
		case c == ':':
			sub = true
		case c >= '0' && c <= '9' && !sub && count <= len(a) && a[count-1] < 1<<24:
			a[count-1] = a[count-1]*10 + int(c-'0')
		}
	}
	return a, count
}

func mouse(b []byte, down bool) Event {
	a, count := params(b)
	if count != 3 {
		return Event{}
	}
	c := a[0]
	ev := Event{Kind: EventMouse, X: a[1] - 1, Y: a[2] - 1, Press: down, Motion: c&32 != 0}
	if c&4 != 0 {
		ev.Mod |= Shift
	}
	if c&8 != 0 {
		ev.Mod |= Alt
	}
	if c&16 != 0 {
		ev.Mod |= Ctrl
	}
	switch {
	case c&64 != 0:
		ev.Button = WheelUp + Button(c&3)
	case c&3 != 3:
		ev.Button = ButtonLeft + Button(c&3)
	}
	return ev
}

func kittyKey(ev Event, code int) Event {
	switch code {
	case 9:
		ev.Key = KeyTab
	case 13, 57414:
		ev.Key = KeyEnter
	case 27:
		ev.Key = KeyEscape
	case 127, 8:
		ev.Key = KeyBackspace
	default:
		if code < ' ' || code > utf8.MaxRune || code >= 57344 && code <= 63743 {
			return Event{} // keys we have no name for
		}
		ev.Rune = rune(code)
	}
	return ev
}

func letterKey(c byte) Key {
	switch c {
	case 'A':
		return KeyUp
	case 'B':
		return KeyDown
	case 'C':
		return KeyRight
	case 'D':
		return KeyLeft
	case 'H':
		return KeyHome
	case 'F':
		return KeyEnd
	case 'P', 'Q', 'R', 'S':
		return KeyF1 + Key(c-'P')
	}
	return 0
}

func tildeKey(n int) Key {
	switch {
	case n == 1 || n == 7:
		return KeyHome
	case n == 2:
		return KeyInsert
	case n == 3:
		return KeyDelete
	case n == 4 || n == 8:
		return KeyEnd
	case n == 5:
		return KeyPageUp
	case n == 6:
		return KeyPageDown
	case n >= 11 && n <= 15:
		return KeyF1 + Key(n-11)
	case n >= 17 && n <= 21:
		return KeyF6 + Key(n-17)
	case n == 23 || n == 24:
		return KeyF11 + Key(n-23)
	}
	return 0
}
