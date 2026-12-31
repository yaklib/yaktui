package yaktui_test

import (
	"log"

	"github.com/yaklib/yaktui"
)

var (
	bar   = yaktui.Style{Attr: yaktui.Reverse}.ID()
	green = yaktui.Style{Fg: yaktui.Indexed(2)}.ID()
)

// Example waits for one key at a time. For timed updates and batched
// input, run go run ./examples/counter from the repository root.
func Example() {
	t, err := yaktui.Open(yaktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer t.Close()

	count := 0
	for {
		head, body := t.Screen().Region().SplitTop(1)
		head.Line(0, bar).Text(" + to count, q to quit").Fill()
		body.Fill(0)
		body.Line(1, 0).Left(" 개수", 10).Style(green).Int(count, 6, ' ').Fill()
		if err := t.Flush(); err != nil {
			return // the terminal is gone; log.Fatal would skip Close
		}

		switch ev := t.Wait(); {
		case ev.Is('+'):
			count++
		case ev.Is('q'), ev.IsCtrl('c'), ev.Kind == yaktui.EventQuit:
			return
		}
	}
}

// ExampleTerm_Poll counts queued key presses before drawing again.
func ExampleTerm_Poll() {
	t, err := yaktui.Open(yaktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer t.Close()

	count := 0
	for {
		t.Screen().Region().Line(0, bar).Text(" + 개수 ").Int(count, 6, ' ').Text("   q 종료").Fill()
		if err := t.Flush(); err != nil {
			return
		}

		// 첫 입력은 기다리고, 이미 도착한 입력은 최대 63개 더 꺼낸다.
		ev := t.Wait()
		for n := 1; ; n++ {
			switch {
			case ev.Is('+'):
				count++
			case ev.Is('q'), ev.IsCtrl('c'), ev.Kind == yaktui.EventQuit:
				return
			}
			if n == 64 {
				break
			}
			var ok bool
			ev, ok = t.Poll()
			if !ok {
				break
			}
		}
	}
}
