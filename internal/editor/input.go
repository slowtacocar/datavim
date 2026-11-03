package editor

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func nvimKey(event *tcell.EventKey) string {
	modifiers := event.Modifiers()
	prefix := ""
	if modifiers&tcell.ModCtrl != 0 {
		prefix += "C-"
	}
	if modifiers&tcell.ModAlt != 0 {
		prefix += "M-"
	}
	if modifiers&tcell.ModShift != 0 {
		prefix += "S-"
	}
	if event.Key() == tcell.KeyRune {
		r := event.Rune()
		if prefix == "" {
			return strings.ReplaceAll(string(r), "<", "<lt>")
		}
		if r == ' ' {
			return "<" + prefix + "Space>"
		}
		return "<" + prefix + string(r) + ">"
	}
	names := map[tcell.Key]string{tcell.KeyEnter: "CR", tcell.KeyEscape: "Esc", tcell.KeyBackspace: "BS", tcell.KeyBackspace2: "BS", tcell.KeyTab: "Tab", tcell.KeyBacktab: "S-Tab", tcell.KeyDelete: "Del", tcell.KeyInsert: "Insert", tcell.KeyUp: "Up", tcell.KeyDown: "Down", tcell.KeyLeft: "Left", tcell.KeyRight: "Right", tcell.KeyHome: "Home", tcell.KeyEnd: "End", tcell.KeyPgUp: "PageUp", tcell.KeyPgDn: "PageDown"}
	if name, ok := names[event.Key()]; ok {
		return "<" + prefix + name + ">"
	}
	if event.Key() >= tcell.KeyCtrlA && event.Key() <= tcell.KeyCtrlZ {
		return fmt.Sprintf("<C-%c>", 'a'+rune(event.Key()-tcell.KeyCtrlA))
	}
	return ""
}
func (e *Editor) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return e.WrapInputHandler(func(event *tcell.EventKey, focus func(tview.Primitive)) {
		if !e.Ready() {
			return
		}
		if key := nvimKey(event); key != "" {
			e.Client().Input(key)
		}
	})
}
func (e *Editor) PasteHandler() func(string, func(tview.Primitive)) {
	return e.WrapPasteHandler(func(text string, focus func(tview.Primitive)) {
		if e.Ready() {
			var ok bool
			e.Client().ExecLua("return vim.api.nvim_paste(...)", &ok, text, false, -1)
		}
	})
}
func (e *Editor) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return e.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		mx, my := event.Position()
		if !e.InRect(mx, my) && e.mouseButton == "" {
			return false, nil
		}
		if !e.Ready() {
			return true, nil
		}
		x, y, w, h := e.GetInnerRect()
		row, col := min(max(0, my-y), max(0, h-1)), min(max(0, mx-x), max(0, w-1))
		mod := ""
		if event.Modifiers()&tcell.ModShift != 0 {
			mod += "S-"
		}
		if event.Modifiers()&tcell.ModCtrl != 0 {
			mod += "C-"
		}
		mod = strings.TrimSuffix(mod, "-")
		v := e.Client()
		switch action {
		case tview.MouseScrollDown:
			v.InputMouse("wheel", "down", mod, 0, row, col)
		case tview.MouseScrollUp:
			v.InputMouse("wheel", "up", mod, 0, row, col)
		case tview.MouseScrollLeft:
			v.InputMouse("wheel", "left", mod, 0, row, col)
		case tview.MouseScrollRight:
			v.InputMouse("wheel", "right", mod, 0, row, col)
		case tview.MouseLeftDown, tview.MouseMiddleDown, tview.MouseRightDown:
			focus(e)
			button := "left"
			if action == tview.MouseMiddleDown {
				button = "middle"
			}
			if action == tview.MouseRightDown {
				button = "right"
			}
			e.mouseButton = button
			v.InputMouse(button, "press", mod, 0, row, col)
			return true, e
		case tview.MouseMove:
			if e.mouseButton != "" {
				v.InputMouse(e.mouseButton, "drag", mod, 0, row, col)
				return true, e
			}
		case tview.MouseLeftUp, tview.MouseMiddleUp, tview.MouseRightUp:
			if e.mouseButton != "" {
				v.InputMouse(e.mouseButton, "release", mod, 0, row, col)
			}
			e.mouseButton = ""
			return true, nil
		}
		return true, nil
	})
}
