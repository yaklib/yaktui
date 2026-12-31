package yaktui

import (
	"os"
	"testing"
	"time"
)

func pipeTerm(t testing.TB) (*Term, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	conn, err := r.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	term := &Term{tty: r, conn: conn, interval: time.Second}
	term.initReader()
	return term, w
}

func TestPoll(t *testing.T) {
	term, w := pipeTerm(t)
	if ev, ok := term.Poll(); ok || ev.Kind != 0 {
		t.Fatalf("empty: %+v, %v", ev, ok)
	}
	w.WriteString("jk")
	if ev := term.Wait(); !ev.Is('j') {
		t.Fatal(ev)
	}
	if ev, ok := term.Poll(); !ok || !ev.Is('k') {
		t.Fatal(ev, ok)
	}
	w.WriteString("\x1b")
	if ev, ok := term.Poll(); ok {
		t.Fatalf("incomplete escape: %+v", ev)
	}
	w.WriteString("[A")
	if ev, ok := term.Poll(); !ok || ev.Key != KeyUp {
		t.Fatal(ev, ok)
	}
	w.Close()
	for range 2 {
		if ev, ok := term.Poll(); !ok || ev.Kind != EventQuit {
			t.Fatal(ev, ok)
		}
	}
}

func TestPollWake(t *testing.T) {
	term, w := pipeTerm(t)
	term.Wake()
	w.WriteString("j")
	if ev, ok := term.Poll(); !ok || !ev.Is('j') {
		t.Fatal(ev, ok)
	}
	if ev, ok := term.Poll(); !ok || ev.Kind != EventWake {
		t.Fatal(ev, ok)
	}
	term.Wake()
	if ev, ok := term.Poll(); ok {
		t.Fatalf("early wake: %+v", ev)
	}
	term.nextWake = longAgo
	if ev := term.Wait(); ev.Kind != EventWake {
		t.Fatal(ev)
	}
}

func BenchmarkPollEmpty(b *testing.B) {
	term, _ := pipeTerm(b)
	for b.Loop() {
		term.Poll()
	}
}

func TestWaitUntilTimeout(t *testing.T) {
	term, w := pipeTerm(t)
	deadline := time.Now().Add(5 * time.Millisecond)
	if ev, ok := term.WaitUntil(deadline); ok || ev.Kind != 0 || time.Now().Before(deadline) {
		t.Fatalf("timeout: %+v, %v", ev, ok)
	}
	w.WriteString("jk")
	if ev, ok := term.WaitUntil(longAgo); !ok || !ev.Is('j') {
		t.Fatal(ev, ok)
	}
	if ev, ok := term.WaitUntil(time.Time{}); !ok || !ev.Is('k') {
		t.Fatal(ev, ok)
	}
}

func TestWaitUntilEscape(t *testing.T) {
	term, w := pipeTerm(t)
	w.WriteString("\x1b")
	if ev, ok := term.WaitUntil(time.Now().Add(time.Millisecond)); ok {
		t.Fatalf("partial sequence: %+v", ev)
	}
	w.WriteString("[A")
	if ev, ok := term.WaitUntil(time.Now().Add(time.Second)); !ok || ev.Key != KeyUp {
		t.Fatal(ev, ok)
	}
	w.WriteString("\x1b")
	if ev, ok := term.WaitUntil(time.Now().Add(time.Second)); !ok || ev.Key != KeyEscape {
		t.Fatal(ev, ok)
	}
}

func TestWaitUntilWakePriority(t *testing.T) {
	term, w := pipeTerm(t)
	w.WriteString("jkl")
	if ev := term.Wait(); !ev.Is('j') {
		t.Fatal(ev)
	}
	term.Wake()
	term.Wake()
	if ev := term.Wait(); !ev.Is('k') {
		t.Fatal(ev)
	}
	if ev, ok := term.Poll(); !ok || ev.Kind != EventWake {
		t.Fatalf("buffered input starved wake: %+v", ev)
	}
	if ev := term.Wait(); !ev.Is('l') {
		t.Fatal(ev)
	}
	if term.woken.Load() {
		t.Fatal("duplicate wake")
	}
}

func TestWaitUntilConcurrentWake(t *testing.T) {
	term, _ := pipeTerm(t)
	term.nextWake = time.Now().Add(time.Second)
	done := make(chan struct{})
	go func() {
		time.Sleep(time.Millisecond)
		term.Wake()
		close(done)
	}()
	deadline := time.Now().Add(20 * time.Millisecond)
	ev, ok := term.WaitUntil(deadline)
	<-done
	if ok || time.Now().Before(deadline) || !term.woken.Load() {
		t.Fatalf("wake replaced caller deadline: %+v, %v", ev, ok)
	}
	due := time.Now().Add(5 * time.Millisecond)
	term.nextWake = due
	if ev, ok := term.WaitUntil(time.Now().Add(time.Second)); !ok || ev.Kind != EventWake || time.Now().Before(due) {
		t.Fatalf("lost wake: %+v, %v", ev, ok)
	}
}
