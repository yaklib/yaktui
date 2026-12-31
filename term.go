// Package yaktui is a small, low-level terminal UI library: a grid of cells,
// an encoder that sends only what changed, and event-driven input.
//
// There is no frame clock. A program sleeps in Term.Wait until there is
// something to do:
//
//	t, err := yaktui.Open(yaktui.Options{})
//	if err != nil { ... }
//	defer t.Close()
//	for {
//		draw(t.Screen().Region()) // everything, every time
//		if err := t.Flush(); err != nil { ... }
//		switch ev := t.Wait(); {
//		case ev.Is('q'), ev.IsCtrl('c'), ev.Kind == yaktui.EventQuit:
//			return
//		}
//	}
//
// Always leave the loop on EventQuit: from then on Wait returns it at once,
// every time. Ctrl-C is a key like any other and does not end the program.
//
// See docs/DESIGN.md for how it works and why.
package yaktui

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Options configures a Term. The zero value is a good default.
type Options struct {
	// MaxFPS limits how often EventWake is returned. It defaults to 60.
	MaxFPS int

	// Mouse enables mouse events, MouseMotion also those without a button.
	Mouse       bool
	MouseMotion bool
}

// How long to wait after an ESC for the rest of a sequence. Terminals with the
// Kitty keyboard protocol send an unambiguous Escape and never get here.
const escDelay = 25 * time.Millisecond

const (
	enterSeq = "\x1b[?1049h\x1b[?2004h\x1b[>1u"
	leaveSeq = "\x1b[<u\x1b[?2004l\x1b[r\x1b[m\x1b[?25h\x1b[?1049l"
	mouseOn  = "\x1b[?1002h\x1b[?1006h"
	motionOn = "\x1b[?1003h\x1b[?1006h"
	mouseOff = "\x1b[?1006l\x1b[?1003l\x1b[?1002l"
)

// Term is the terminal of the process. Only Wake may be called from other
// goroutines than the one that uses the Term.
type Term struct {
	in, out int
	// The terminal opened once more, without blocking, so that waiting is up
	// to the runtime's poller. A thread blocked in a system call would keep the
	// runtime's monitor thread waking up. Changing stdin instead would affect
	// other processes that share it.
	tty     *os.File
	conn    syscall.RawConn
	read    func(fd uintptr) bool // sets readN and readE
	readNow func(fd uintptr)
	readN   int
	readE   syscall.Errno
	saved   unix.Termios
	mouse   bool
	screen  *Screen
	frame   []byte

	buf   []byte // input, unread from pos on
	pos   int
	since time.Time // when the last input came
	parse parser

	woken       atomic.Bool
	resized     atomic.Bool
	quit        atomic.Bool
	signals     chan os.Signal
	interval    time.Duration
	nextWake    time.Time // owned by the event loop
	wakePending bool      // one input event already went ahead of a due wake
	eof         bool
}

// Open takes over the terminal on stdin and stdout. Call Close to give it back.
func Open(o Options) (*Term, error) {
	t := &Term{in: int(os.Stdin.Fd()), out: int(os.Stdout.Fd()), mouse: o.Mouse || o.MouseMotion}
	saved, err := unix.IoctlGetTermios(t.in, ioctlGetTermios)
	if err != nil {
		return nil, fmt.Errorf("yaktui: stdin is not a terminal: %w", err)
	}
	t.saved = *saved
	w, h, err := t.size()
	if err != nil {
		return nil, fmt.Errorf("yaktui: stdout is not a terminal: %w", err)
	}
	t.screen = NewScreen(w, h)
	if o.MaxFPS <= 0 {
		o.MaxFPS = 60
	}
	t.interval = time.Second / time.Duration(o.MaxFPS)

	if err := t.openTTY(); err != nil {
		return nil, fmt.Errorf("yaktui: open terminal: %w", err)
	}

	raw := t.saved
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag = raw.Cflag&^(unix.CSIZE|unix.PARENB) | unix.CS8
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(t.in, ioctlSetTermios, &raw); err != nil {
		return nil, errors.Join(fmt.Errorf("yaktui: raw mode: %w", err), t.tty.Close())
	}

	t.signals = make(chan os.Signal, 4)
	signal.Notify(t.signals, unix.SIGWINCH, unix.SIGTERM, unix.SIGHUP)
	go t.watch(t.signals)

	seq := enterSeq
	if o.MouseMotion {
		seq += motionOn
	} else if o.Mouse {
		seq += mouseOn
	}
	if err := t.write([]byte(seq)); err != nil {
		return nil, errors.Join(err, t.Close())
	}
	return t, nil
}

// Close restores the terminal.
func (t *Term) Close() error {
	if t.signals == nil {
		return nil
	}
	signal.Stop(t.signals)
	close(t.signals)
	t.signals = nil
	seq := leaveSeq
	if t.mouse {
		seq = mouseOff + seq
	}
	err := t.write([]byte(seq))
	return errors.Join(err, unix.IoctlSetTermios(t.in, ioctlSetTermios, &t.saved), t.tty.Close())
}

func (t *Term) openTTY() error {
	name, err := ttyName(t.in)
	if err != nil {
		return err
	}
	if t.tty, err = os.OpenFile(name, os.O_RDONLY|unix.O_NOCTTY|unix.O_NONBLOCK, 0); err != nil {
		return err
	}
	// Fails if the poller does not support the device, like /dev/tty on macOS.
	if err = t.tty.SetReadDeadline(time.Time{}); err == nil {
		t.conn, err = t.tty.SyscallConn()
	}
	if err != nil {
		return errors.Join(err, t.tty.Close())
	}
	t.initReader()
	return nil
}

func (t *Term) initReader() {
	t.read = func(fd uintptr) bool {
		// The read never blocks, so the runtime need not know about it. A
		// regular system call would set off its monitor thread every time.
		free := t.buf[len(t.buf):cap(t.buf)]
		n, _, errno := unix.RawSyscall(unix.SYS_READ, fd, uintptr(unsafe.Pointer(&free[0])), uintptr(len(free)))
		t.readN, t.readE = int(n), errno
		return errno != unix.EAGAIN && errno != unix.EINTR
	}
	t.readNow = func(fd uintptr) { t.read(fd) }
}

func (t *Term) watch(signals <-chan os.Signal) {
	for sig := range signals {
		if sig == unix.SIGWINCH {
			t.resized.Store(true)
		} else {
			t.quit.Store(true)
		}
		t.interrupt()
	}
}

func (t *Term) size() (w, h int, err error) {
	ws, err := unix.IoctlGetWinsize(t.out, unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, err
	}
	if ws.Col == 0 || ws.Row == 0 {
		return 80, 24, nil
	}
	return int(ws.Col), int(ws.Row), nil
}

// Screen returns the screen to draw on.
func (t *Term) Screen() *Screen { return t.screen }

// Flush sends the changes to the terminal in a single write.
func (t *Term) Flush() error {
	t.frame = t.screen.AppendFrame(t.frame[:0])
	if len(t.frame) == 0 {
		return nil
	}
	if err := t.write(t.frame); err != nil {
		t.screen.Invalidate()
		return err
	}
	return nil
}

func (t *Term) write(b []byte) error {
	for len(b) > 0 {
		n, err := unix.Write(t.out, b)
		switch err {
		case nil:
			b = b[n:]
		case unix.EINTR:
		case unix.EAGAIN:
			fds := [1]unix.PollFd{{Fd: int32(t.out), Events: unix.POLLOUT}}
			if _, err := unix.Poll(fds[:], -1); err != nil && err != unix.EINTR {
				return fmt.Errorf("yaktui: write: %w", err)
			}
		default:
			return fmt.Errorf("yaktui: write: %w", err)
		}
	}
	return nil
}

// Wake requests EventWake. It is safe to call from any goroutine.
// Requests coalesce until the event is delivered.
func (t *Term) Wake() {
	if !t.woken.Swap(true) {
		// Only the event loop knows the earliest of the caller, ESC and
		// frame deadlines. Never overwrite a shorter wait with a later one.
		t.interrupt()
	}
}

func (t *Term) interrupt() { _ = t.tty.SetReadDeadline(longAgo) }

var longAgo = time.Unix(1, 0)

// Wait blocks until an event is ready.
func (t *Term) Wait() Event {
	ev, _ := t.WaitUntil(time.Time{})
	return ev
}

// Poll consumes one ready event without waiting. Use Wait for the first
// event, then Poll a bounded number of times to batch input before drawing.
func (t *Term) Poll() (Event, bool) {
	return t.WaitUntil(longAgo)
}

// WaitUntil waits for one event up to deadline. It returns (Event{}, false)
// on timeout. A zero deadline waits indefinitely. A past deadline acts like
// Poll. Incomplete input is preserved for the next call.
// All three methods resize the screen before returning EventResize and
// keep returning EventQuit once the terminal has closed its input.
func (t *Term) WaitUntil(deadline time.Time) (Event, bool) {
	for {
		ev := t.readEvent(deadline)
		if ev.Kind == EventResize {
			w, h, err := t.size()
			if err != nil || (w == t.screen.w && h == t.screen.h) {
				continue
			}
			t.screen.Resize(w, h)
		}
		return ev, ev.Kind != 0
	}
}

// readEvent handles input and notifications without accessing the screen.
func (t *Term) readEvent(deadline time.Time) Event {
	for {
		now := time.Now()
		woken := t.woken.Load()
		due := woken && !now.Before(t.nextWake)
		if !t.wakePending {
			if ev, ok := t.input(now); ok {
				t.wakePending = due
				return ev
			}
		}

		wait := !due && (deadline.IsZero() || now.Before(deadline))
		if wait {
			until := deadline
			if t.pos < len(t.buf) && !t.parse.pasting {
				until = earlier(until, t.since.Add(escDelay))
			}
			if woken {
				until = earlier(until, t.nextWake)
			}
			// Recheck notifications after arming the deadline. An interrupt
			// just before SetReadDeadline would otherwise be lost.
			_ = t.tty.SetReadDeadline(until)
			if !woken && t.woken.Load() {
				continue
			}
		}
		if t.quit.Load() || t.eof {
			return Event{Kind: EventQuit}
		}
		if t.resized.Swap(false) {
			return Event{Kind: EventResize}
		}
		if wait {
			t.fill(true)
			continue
		}

		// Give ready input one turn before a due wake, even under a flood.
		if !t.wakePending && t.fill(false) {
			if ev, ok := t.input(time.Now()); ok {
				t.wakePending = due
				return ev
			}
		}
		if t.eof {
			return Event{Kind: EventQuit}
		}
		if !due {
			return Event{}
		}
		t.nextWake = time.Now().Add(t.interval)
		t.wakePending = false
		t.woken.Store(false)
		return Event{Kind: EventWake}
	}
}

// A zero deadline means no limit.
func earlier(deadline, other time.Time) time.Time {
	if deadline.IsZero() || other.Before(deadline) {
		return other
	}
	return deadline
}

func (t *Term) input(now time.Time) (Event, bool) {
	for t.pos < len(t.buf) {
		ev, n := t.parse.next(t.buf[t.pos:], now.Sub(t.since) >= escDelay)
		if n == 0 {
			return Event{}, false
		}
		t.pos += n
		if ev.Kind != 0 {
			return ev, true
		}
	}
	t.buf, t.pos = t.buf[:0], 0
	return Event{}, false
}

// fill reads input and reports whether there was any. If wait is set it blocks
// until there is, or until the read deadline.
func (t *Term) fill(wait bool) bool {
	// Keep what is unread, at the start of the buffer.
	t.buf = t.buf[:copy(t.buf, t.buf[t.pos:])]
	t.pos = 0
	const chunk = 4096
	if cap(t.buf)-len(t.buf) < chunk {
		t.buf = append(make([]byte, 0, len(t.buf)+2*chunk), t.buf...)
	}

	t.readN, t.readE = 0, unix.EAGAIN
	if wait {
		if err := t.conn.Read(t.read); err != nil {
			t.eof = !errors.Is(err, os.ErrDeadlineExceeded)
			return false
		}
	} else if err := t.conn.Control(t.readNow); err != nil {
		t.eof = true
		return false
	}
	switch {
	case t.readE == unix.EAGAIN || t.readE == unix.EINTR:
		return false
	case t.readE != 0 || t.readN <= 0:
		t.eof = true
		return false
	}
	t.buf = t.buf[:len(t.buf)+t.readN]
	t.since = time.Now()
	return true
}
