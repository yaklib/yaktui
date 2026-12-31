// Run from the repository root with go run ./examples/clocks.
package main

import (
	"log"
	"time"

	"github.com/yaklib/yaktui"
)

var (
	seoul   = location("Asia/Seoul")
	newYork = location("America/New_York")
)

func location(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		log.Fatal(err)
	}
	return loc
}

func main() {
	t, err := yaktui.Open(yaktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer t.Close()

	for {
		now := time.Now()
		App(t.Screen().Region())
		if err := t.Flush(); err != nil {
			return
		}

		// 초가 바뀌거나 창 크기가 달라지면 다시 그린다.
		next := now.Truncate(time.Second).Add(time.Second)
		ev, _ := t.WaitUntil(next)
		if ev.Is('q') || ev.IsCtrl('c') || ev.Kind == yaktui.EventQuit {
			return
		}
	}
}

// App은 화면을 나누고 각 영역을 담당할 컴포넌트를 호출한다.
func App(screen yaktui.Region) {
	top, bottom := screen.SplitTop(screen.H / 2)
	KoreaClock(top)
	USClock(bottom)
}

var titleStyle = yaktui.Style{Attr: yaktui.Reverse}.ID()

func KoreaClock(r yaktui.Region) {
	now := time.Now().In(seoul)
	r.Line(0, titleStyle).Text("  한국 · 서울").Fill()
	r.Line(1, 0).Text("  ").Text(now.Format("15:04:05")).Fill()
}

func USClock(r yaktui.Region) {
	now := time.Now().In(newYork)
	r.Line(0, titleStyle).Text("  미국 · 뉴욕").Fill()
	r.Line(1, 0).Text("  ").Text(now.Format("15:04:05")).Fill()
}
