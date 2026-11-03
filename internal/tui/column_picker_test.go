package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
)

func TestColumnPickerJumpsWithoutChangingRow(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() {
		u.closeDialog()
		u.table.SetResult(wideResult(100, 150))
		u.table.top = 5
		u.table.row = 8
		u.app.SetFocus(u.table)
	})
	waitUI(t, u, func() bool { return !u.modal && u.table.HasFocus() })
	screen.InjectKey(tcell.KeyCtrlF, 0, 0)
	waitUI(t, u, func() bool { return u.columnPicker != nil })
	u.post(func() { u.columnPicker.input.SetText("col0149") })
	waitUI(t, u, func() bool { return u.columnPicker.list.GetItemCount() == 1 })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && u.table.col == 149 && u.table.HasFocus() })
	u.post(func() {
		if u.table.top != 5 || u.table.row != 8 {
			t.Error("column jump changed vertical position")
		}
		_, _, _, _, vw, _ := u.table.dimensions()
		r := u.table.result
		if r.Offsets[149] < u.table.left || r.Offsets[150] > u.table.left+vw {
			t.Error("selected column was not brought into view")
		}
	})
	screen.InjectKey(tcell.KeyRune, 'y', 0)
	waitUI(t, u, func() bool { return string(screen.GetClipboardData()) == "value_0149" })
}
func TestColumnPickerDuplicatesAndUnicode(t *testing.T) {
	r := &database.Result{Columns: []string{"id", "id", "café_雪"}}
	p := &columnPicker{tab: &workspaceTab{table: newTable()}, result: r, list: tview.NewList(), info: tview.NewTextView()}
	for _, name := range r.Columns {
		p.folded = append(p.folded, []rune(strings.ToLower(name)))
	}
	p.filter("id")
	a, _ := p.list.GetItemText(0)
	b, _ := p.list.GetItemText(1)
	if a == b || p.matches[0].index != 0 || p.matches[1].index != 1 {
		t.Fatal("duplicate columns are indistinguishable")
	}
	p.filter("C雪")
	if len(p.matches) != 1 || p.matches[0].index != 2 {
		t.Fatal("Unicode fuzzy search failed")
	}
	p.filter("missing")
	if len(p.matches) != 0 {
		t.Fatal("missing column matched")
	}
}
