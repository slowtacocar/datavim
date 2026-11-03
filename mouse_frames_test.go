package main

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestWheelBurstCoalescesFramesWithoutDroppingSteps(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.name == "Demo" && !u.busy && !u.modal })
	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT * FROM demo")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && u.table.result != nil })
	var frames, steps atomic.Int64
	var x, y int
	u.post(func() {
		x, y, _, _ = u.table.GetInnerRect()
		x += 10
		y += 2
		after := u.app.GetAfterDrawFunc()
		u.app.SetAfterDrawFunc(func(s tcell.Screen) {
			frames.Add(1)
			if after != nil {
				after(s)
			}
		})
		u.app.SetMouseCapture(func(e *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
			switch action {
			case tview.MouseScrollUp, tview.MouseScrollDown:
				steps.Add(1)
			}
			return e, action
		})
	})
	waitUI(t, u, func() bool { return x > 0 })
	frames.Store(0)
	started := time.Now()
	const pairs = 500
	for i := 0; i < pairs; i++ {
		screen.PostEventWait(tcell.NewEventMouse(x, y, tcell.WheelDown, 0))
		screen.PostEventWait(tcell.NewEventMouse(x, y, tcell.WheelUp, 0))
	}
	for i := 0; i < 20; i++ {
		screen.PostEventWait(tcell.NewEventMouse(x, y, tcell.WheelDown, 0))
	}
	waitUI(t, u, func() bool { return steps.Load() == 2*pairs+20 && u.table.top == 20 })
	if n := frames.Load(); n >= 200 {
		t.Fatalf("wheel events still redraw individually: %d frames for %d steps", n, steps.Load())
	}
	screen.InjectKey(tcell.KeyCtrlK, 0, 0)
	waitUI(t, u, func() bool { return u.editor.HasFocus() })
	t.Logf("%d wheel steps, %d frames, %s", steps.Load(), frames.Load(), time.Since(started))
}
