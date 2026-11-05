package tui

import (
	"sort"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func (t *virtualTable) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return t.WrapInputHandler(func(e *tcell.EventKey, focus func(tview.Primitive)) {
		_, _, _, _, vw, vh := t.dimensions()
		switch e.Key() {
		case tcell.KeyUp:
			t.row--
		case tcell.KeyDown:
			t.row++
		case tcell.KeyLeft:
			t.col--
		case tcell.KeyRight:
			t.col++
		case tcell.KeyPgDn:
			t.row += max(1, vh)
		case tcell.KeyPgUp:
			t.row -= max(1, vh)
		case tcell.KeyHome:
			t.left = 0
			t.top = 0
			t.row = 0
			t.col = 0
		case tcell.KeyEnd:
			if t.result != nil {
				t.row = len(t.result.Rows) - 1
			}
		case tcell.KeyCtrlC:
			t.copyCell()
			return
		case tcell.KeyRune:
			if e.Rune() == 'y' {
				t.copyCell()
				return
			}
			if t.onPage != nil {
				if e.Rune() == ']' {
					t.onPage(1)
				}
				if e.Rune() == '[' {
					t.onPage(-1)
				}
			}
			return
		case tcell.KeyCtrlK:
			if t.onFocusEditor != nil {
				t.onFocusEditor()
			}
			return
		default:
			if e.Modifiers()&tcell.ModShift != 0 {
				t.left += vw / 2
			}
			return
		}
		t.ensureSelected()
	})
}
func (t *virtualTable) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return t.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		mx, my := event.Position()
		x, y, w, h, vw, vh := t.dimensions()
		if !t.InRect(mx, my) && t.drag == "" {
			return false, nil
		}
		switch action {
		case tview.MouseScrollDown:
			if event.Modifiers()&tcell.ModShift != 0 {
				t.left += 6
			} else {
				t.top++
			}
		case tview.MouseScrollUp:
			if event.Modifiers()&tcell.ModShift != 0 {
				t.left -= 6
			} else {
				t.top--
			}
		case tview.MouseScrollRight:
			t.left += 6
		case tview.MouseScrollLeft:
			t.left -= 6
		case tview.MouseLeftDown:
			focus(t)
			if t.result != nil {
				if mx == x+w-1 && my > y {
					t.drag = "vertical"
				} else if my == y+h-1 && mx >= x+7 {
					t.drag = "horizontal"
				} else if my > y && mx >= x+7 {
					t.row = t.top + my - y - 1
					t.col = sort.Search(len(t.result.Columns), func(c int) bool { return t.result.Offsets[c+1] > t.left+mx-x-7 })
				}
			}
		case tview.MouseLeftUp:
			t.drag = ""
			return true, nil
		}
		if t.result != nil {
			if t.drag == "vertical" {
				t.top = (my - y - 1) * max(0, len(t.result.Rows)-vh) / max(1, vh-1)
			}
			if t.drag == "horizontal" {
				t.left = (mx - x - 7) * max(0, t.result.Offsets[len(t.result.Columns)]-vw) / max(1, vw-1)
			}
		}
		t.clamp()
		if t.drag != "" {
			return true, t
		}
		return true, nil
	})
}

func (t *virtualTable) PasteHandler() func(string, func(tview.Primitive)) {
	return t.WrapPasteHandler(func(text string, focus func(tview.Primitive)) {
		if t.onPaste != nil {
			t.onPaste(text)
		}
	})
}
