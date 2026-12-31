// Run from the repository root with go run ./examples/counter.
package main

import (
	"log"
	"time"

	"github.com/yaklib/yaktui"
)

var clockBar = yaktui.Style{Attr: yaktui.Reverse}.ID()

// 시계는 카운터 상태를 참조하지 않는다.
func drawClock(header yaktui.Region, now time.Time) {
	h, m, s := now.Clock()
	header.Line(0, clockBar).Text(" 현재 시간 ").
		Int(h, 2, '0').Text(":").Int(m, 2, '0').Text(":").Int(s, 2, '0').Fill()
}

type counter struct {
	count int
	next  time.Time // 자동 증가가 꺼져 있으면 영값
}

func drawCounter(body yaktui.Region, c counter) {
	body.Line(0, 0).Text(" + 더하기   s 자동 시작/정지   q 종료").Fill()
	body.Line(2, 0).Text(" 개수 ").Int(c.count, 6, ' ').Fill()
	if c.next.IsZero() {
		body.Line(3, 0).Text(" 자동 증가 꺼짐").Fill()
	} else {
		body.Line(3, 0).Text(" 자동 증가 켜짐 (1초마다)").Fill()
	}
}

func main() {
	t, err := yaktui.Open(yaktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer t.Close()

	var c, shown counter
	var shownSecond time.Time
	redrawAll := true
	for {
		now := time.Now()
		second := now.Truncate(time.Second)
		if !c.next.IsZero() && !now.Before(c.next) {
			// 늦게 깨어난 경우에도 경과한 초만큼 따라잡는다.
			steps := 1 + now.Sub(c.next)/time.Second
			c.count += int(steps)
			c.next = c.next.Add(steps * time.Second)
		}

		// 화면에 이전 내용이 남아 있으므로 바뀐 영역만 다시 그린다.
		header, body := t.Screen().Region().SplitTop(1)
		if redrawAll || !second.Equal(shownSecond) {
			drawClock(header, now)
			shownSecond = second
		}
		if redrawAll || c != shown {
			drawCounter(body, c)
			shown = c
		}
		redrawAll = false
		if err := t.Flush(); err != nil {
			return
		}

		// 시계는 초가 바뀔 때, 카운터는 s를 누른 시점부터 1초마다 갱신한다.
		deadline := second.Add(time.Second)
		if !c.next.IsZero() && c.next.Before(deadline) {
			deadline = c.next
		}
		ev, ok := t.WaitUntil(deadline)
		for n := 1; ok; n++ {
			switch {
			case ev.Kind == yaktui.EventQuit, ev.Is('q'), ev.IsCtrl('c'):
				return
			case ev.Kind == yaktui.EventResize:
				redrawAll = true
			case ev.Is('+'):
				c.count++
			case ev.Is('s'):
				if c.next.IsZero() {
					c.next = time.Now().Add(time.Second)
				} else {
					c.next = time.Time{}
				}
			}
			// 연속 입력 중에도 시계와 카운터를 갱신할 기회를 준다.
			if n == 64 {
				break
			}
			ev, ok = t.Poll()
		}
	}
}
