package main

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// tview normally redraws after every consumed mouse event. Wheel and hover
// updates can be applied immediately while painting their latest state on the
// existing frame timer. The wrapped widget still receives every event in order.
type frameMouseRoot struct {
	tview.Primitive
	redraw func()
}

func (r *frameMouseRoot) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	handler := r.Primitive.MouseHandler()
	if handler == nil {
		return nil
	}
	return func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		consumed, capture := handler(action, event, focus)
		deferDraw := false
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown, tview.MouseScrollLeft, tview.MouseScrollRight:
			deferDraw = true
		case tview.MouseMove:
			// Keep button drags immediate. Wheel bits do not count as held buttons.
			deferDraw = event.Buttons()&(tcell.Button1|tcell.Button2|tcell.Button3) == 0
		}
		if consumed && deferDraw {
			r.redraw()
			return false, capture
		}
		return consumed, capture
	}
}
