package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
	"datavim/internal/testutil"
)

func setEditText(t *testing.T, u *Workbench, value string) {
	t.Helper()
	done := make(chan struct{})
	u.post(func() {
		defer close(done)
		_, dialog := u.pages.GetFrontPage()
		form := findForm(dialog)
		if form == nil {
			t.Error("value form missing")
			return
		}
		item := form.GetFormItemByLabel("Value")
		area, ok := item.(*tview.TextArea)
		if !ok {
			t.Error("value textarea missing")
			return
		}
		area.SetText(value, true)
	})
	<-done
}
func TestUITableEditUpdateInsertDelete(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() { u.closeDialog(); u.openTableTab("Demo", database.TableName{Schema: "main", Name: "demo"}, nil) })
	waitUI(t, u, func() bool {
		return !u.busy && u.isTable() && u.table.result != nil && len(u.catalogByName["Demo"].PrimaryKeys) == 1
	})
	u.post(func() { u.table.col = 1; u.app.SetFocus(u.table) })
	waitUI(t, u, func() bool { return u.table.HasFocus() })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.modal && u.pendingEdit == nil })
	setEditText(t, u, "edited ' 雪")
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModCtrl)
	waitUI(t, u, func() bool {
		return !u.modal && !u.busy && u.table.result != nil && u.table.result.Rows[0][1].Text == "edited ' 雪"
	})
	screen.InjectKey(tcell.KeyDelete, 0, 0)
	waitUI(t, u, func() bool { return u.modal })
	screen.InjectKey(tcell.KeyTab, 0, 0)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool {
		return !u.modal && !u.busy && u.table.result != nil && u.table.rowMarks[0] == "delete"
	})
	screen.InjectKey(tcell.KeyF6, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && !u.dirty() && u.table.result.Rows[0][0].Text == "2" })
	u.post(func() { filter := `WHERE id = 20000`; u.openTableTab("Demo", *u.saved.Table, &filter) })
	waitUI(t, u, func() bool { return !u.busy && len(u.table.result.Rows) == 0 && u.editor.HasFocus() })

	u.post(func() { u.app.SetFocus(u.table) })
	waitUI(t, u, func() bool { return u.table.HasFocus() })
	screen.InjectKey(tcell.KeyRune, 'a', 0)
	waitUI(t, u, func() bool { return !u.modal && u.table.HasFocus() && len(u.table.result.Rows) == 1 && u.dirty() })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.modal })
	setEditText(t, u, "20000")
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModCtrl)
	waitUI(t, u, func() bool { return !u.modal && u.table.result.Rows[0][0].Text == "20000" })
	screen.InjectKey(tcell.KeyRight, 0, 0)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.modal })
	setEditText(t, u, "new row")
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModCtrl)
	waitUI(t, u, func() bool { return !u.modal && u.table.result.Rows[0][1].Text == "new row" })

	waitUI(t, u, func() bool { return u.dirty() })
	screen.InjectKey(tcell.KeyF6, 0, 0)
	waitUI(t, u, func() bool {
		return !u.busy && !u.dirty() && len(u.table.result.Rows) == 1 && u.table.result.Rows[0][1].Text == "new row"
	})
}
func TestQueryTabsAndTablesWithoutKeysAreNotEditable(t *testing.T) {
	u, _, _ := startTestUI(t)
	u.post(func() {
		u.closeDialog()
		u.table.SetResult(wideResult(1, 2))
		u.app.SetFocus(u.table)
		u.startTableEdit("update")
	})
	waitUI(t, u, func() bool { return !u.modal && strings.Contains(u.status.GetText(false), "only in table tabs") })
}

func TestUIApplyFailureRetainsPendingEdits(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() { u.closeDialog(); u.openTableTab("Demo", database.TableName{Schema: "main", Name: "demo"}, nil) })
	waitUI(t, u, func() bool { return !u.busy && u.isTable() && u.table.result != nil })
	var db *database.Database
	var pager *database.QueryPager
	done := make(chan struct{})
	u.post(func() { db = u.db; pager = u.pager; close(done) })
	<-done

	pager.Stop()
	var before string
	if err := fixtureName(db, &before); err != nil {
		t.Fatal(err)
	}
	u.post(func() {
		req := &tableEditRequest{tab: u.workspaceTab, result: u.table.result, row: 0}
		u.stageTableMutation(req, database.TableMutation{Kind: "update", Table: *u.saved.Table, PrimaryKey: []string{"id"}, Original: map[string]database.Cell{"id": database.FormatCell(1)}, Changes: []database.CellChange{{Name: "name", Value: testutil.ValuePtr("pending")}}})
		req.result = u.table.result
		u.stageTableMutation(req, database.TableMutation{Kind: "insert", Table: *u.saved.Table, PrimaryKey: []string{"id"}, Changes: []database.CellChange{{Name: "id", Value: testutil.ValuePtr("1")}}})
	})
	waitUI(t, u, func() bool { return len(u.edits) == 2 })
	for _, key := range []tcell.Key{tcell.KeyF5, tcell.KeyF8, tcell.KeyCtrlQ} {
		screen.InjectKey(key, 0, 0)
		waitUI(t, u, func() bool { return u.modal })
		screen.InjectKey(tcell.KeyEscape, 0, 0)
		waitUI(t, u, func() bool { return !u.modal && len(u.edits) == 2 && !u.closed })
	}
	var got string
	if err := fixtureName(db, &got); err != nil || got != before {
		t.Fatal("staging wrote to database", err)
	}
	screen.InjectKey(tcell.KeyF6, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && strings.Contains(u.status.GetText(false), "Apply failed") })
	if err := fixtureName(db, &got); err != nil || got != before {
		t.Fatal("partial apply leaked", err)
	}
	u.post(func() {
		if len(u.edits) != 2 {
			t.Error("failure lost pending changes")
		}
		req := &tableEditRequest{tab: u.workspaceTab, result: u.table.result, row: len(u.table.result.Rows) - 1}
		u.stageTableMutation(req, database.TableMutation{Kind: "delete"})
	})
	waitUI(t, u, func() bool { return len(u.edits) == 1 })
	screen.InjectKey(tcell.KeyF6, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && !u.dirty() && u.table.result.Rows[0][1].Text == "pending" })
}

func fixtureName(db *database.Database, target *string) error {
	r, err := db.Execute(context.Background(), "SELECT name FROM demo WHERE id=1")
	if err == nil {
		*target = r.Rows[0][0].Text
	}
	return err
}

func pasteIntoScreen(screen tcell.SimulationScreen, text string) {
	screen.PostEventWait(tcell.NewEventPaste(true))
	for _, r := range text {
		switch r {
		case '\n':
			screen.InjectKey(tcell.KeyEnter, 0, 0)
		case '\t':
			screen.InjectKey(tcell.KeyTab, 0, 0)
		default:
			screen.InjectKey(tcell.KeyRune, r, 0)
		}
	}
	screen.PostEventWait(tcell.NewEventPaste(false))
}

func TestUIBlankRowsAndDirectPaste(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() { u.closeDialog(); u.openTableTab("Demo", database.TableName{Schema: "main", Name: "demo"}, nil) })
	waitUI(t, u, func() bool {
		return !u.busy && u.isTable() && u.table.result != nil && len(u.catalogByName["Demo"].PrimaryKeys) == 1
	})
	u.post(func() { u.app.SetFocus(u.table) })
	waitUI(t, u, func() bool {
		w, h := screen.Size()
		return u.table.HasFocus() && strings.Contains(lineText(screen, h-1, w), "a Add row")
	})
	screen.InjectKey(tcell.KeyRune, 'a', 0)
	waitUI(t, u, func() bool {
		return !u.modal && len(u.table.result.Rows) == 201 && u.table.row == 200 && u.table.top > 0 && u.table.HasFocus()
	})
	checked := make(chan struct{})
	u.post(func() {
		defer close(checked)
		for _, cell := range u.table.result.Rows[200] {
			if cell.Text != "" {
				t.Error("new row should be blank")
			}
		}
		if len(u.edits[-1].mutation.Changes) != 0 {
			t.Error("blank row should omit unset values")
		}
	})
	<-checked
	pasteIntoScreen(screen, "20000")
	waitUI(t, u, func() bool { return !u.modal && u.table.result.Rows[200][0].Text == "20000" })
	screen.InjectKey(tcell.KeyRight, 0, 0)
	value := "new'\tline\n雪"
	pasteIntoScreen(screen, value)
	waitUI(t, u, func() bool { return !u.modal && database.CellRaw(u.table.result.Rows[200][1]) == value })
	screen.InjectKey(tcell.KeyInsert, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && len(u.table.result.Rows) == 202 && u.table.row == 201 })
	screen.InjectKey(tcell.KeyDelete, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && len(u.table.result.Rows) == 201 && len(u.edits) == 1 })
	screen.InjectKey(tcell.KeyF1, 0, 0)
	waitUI(t, u, func() bool {
		if !u.modal {
			return false
		}
		w, h := screen.Size()
		var text strings.Builder
		for y := 0; y < h; y++ {
			text.WriteString(lineText(screen, y, w))
		}
		return strings.Contains(text.String(), "a / Insert") && strings.Contains(text.String(), "Terminal paste")
	})
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	waitUI(t, u, func() bool { return !u.modal })
	screen.InjectKey(tcell.KeyF6, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && !u.dirty() })
	u.post(func() { filter := "WHERE id=20000"; u.openTableTab("Demo", *u.saved.Table, &filter) })
	waitUI(t, u, func() bool {
		return !u.busy && len(u.table.result.Rows) == 1 && database.CellRaw(u.table.result.Rows[0][1]) == value
	})
	u.post(func() { u.table.col = 1; u.app.SetFocus(u.table) })
	waitUI(t, u, func() bool { return u.table.HasFocus() })
	pasteIntoScreen(screen, "replacement")
	waitUI(t, u, func() bool { return !u.modal && u.dirty() && u.table.result.Rows[0][1].Text == "replacement" })
	screen.InjectKey(tcell.KeyF6, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && !u.dirty() && u.table.result.Rows[0][1].Text == "replacement" })
}
