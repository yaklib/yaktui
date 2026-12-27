package yaktui_test

import (
	"log"

	"github.com/yaklib/yaktui"
)

var (
	bar   = yaktui.Style{Attr: yaktui.Reverse}.ID()
	green = yaktui.Style{Fg: yaktui.Indexed(2)}.ID()
)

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
			log.Fatal(err)
		}

		switch ev := t.Wait(); {
		case ev.Is('+'):
			count++
		case ev.Is('q'), ev.IsCtrl('c'), ev.Kind == yaktui.EventQuit:
			return
		}
	}
}
