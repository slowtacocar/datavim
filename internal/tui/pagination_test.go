package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestUIPagination(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.name == "Demo" && !u.busy && !u.modal })
	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT * FROM demo")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return u.pager != nil && !u.busy })
	u.post(func() { u.app.SetFocus(u.table) })
	waitUI(t, u, func() bool { return u.table.HasFocus() })
	screen.InjectKey(tcell.KeyRune, ']', 0)
	waitUI(t, u, func() bool { return !u.busy && u.page.Index == 1 })
	u.post(func() {
		if u.table.result.Rows[0][0].Text != "201" {
			t.Error("wrong second page")
		}
	})
	screen.InjectKey(tcell.KeyRune, '[', 0)
	waitUI(t, u, func() bool { return !u.busy && u.page.Index == 0 })

	u.post(func() {
		x, y, _, _ := u.nextPage.GetRect()
		focus := func(p tview.Primitive) { u.app.SetFocus(p) }
		u.nextPage.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x+1, y, tcell.Button1, 0), focus)
	})
	waitUI(t, u, func() bool { return !u.busy && u.page.Index == 1 })
	screen.InjectKey(tcell.KeyF4, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && !u.page.More })
	u.post(func() { u.movePage(u.workspaceTab, -1) })
	waitUI(t, u, func() bool { return !u.busy && u.page.Index == 0 })

	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 42 AS answer")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool {
		return !u.busy && u.table.result != nil && len(u.table.result.Rows) == 1 && u.table.result.Rows[0][0].Text == "42"
	})
}
