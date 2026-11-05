package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
)

type bufferedRow struct {
	mutation database.TableMutation
	original []database.Cell
	values   []database.Cell
	fields   map[string]bool
	page     int
}

func (t *workspaceTab) dirty() bool { return len(t.edits) > 0 }
func cloneResult(r *database.Result) *database.Result {
	if r == nil {
		return nil
	}
	c := *r
	c.Rows = make([][]database.Cell, len(r.Rows))
	for i, row := range r.Rows {
		c.Rows[i] = append([]database.Cell(nil), row...)
	}
	return &c
}
func (u *Workbench) renderEdits(t *workspaceTab) {
	r := cloneResult(t.page.Result)
	if r == nil {
		return
	}
	t.editRefs = make([]int, len(r.Rows))
	t.table.rowMarks = map[int]string{}
	for i := range r.Rows {
		id := r.RowOffset + i
		t.editRefs[i] = id
		if e := t.edits[id]; e != nil {
			r.Rows[i] = append([]database.Cell(nil), e.values...)
			t.table.rowMarks[i] = e.mutation.Kind
		}
	}
	for _, id := range t.editOrder {
		e := t.edits[id]
		if e == nil || e.mutation.Kind != "insert" || e.page != t.page.Index {
			continue
		}
		t.table.rowMarks[len(r.Rows)] = "insert"
		t.editRefs = append(t.editRefs, id)
		r.Rows = append(r.Rows, append([]database.Cell(nil), e.values...))
	}
	r.Prepare()
	top, left, row, col := t.table.top, t.table.left, t.table.row, t.table.col
	t.table.result = r
	t.table.top, t.table.left, t.table.row, t.table.col = top, left, row, col
	t.table.ensureSelected()
	u.updatePagerBar(t)
	if t.dirty() {
		t.status.SetText(fmt.Sprintf(" %d pending rows · Apply / F6 commits one transaction · Discard / F7", len(t.edits)))
	}
}
func (u *Workbench) stageTableMutation(request *tableEditRequest, m database.TableMutation) {
	t := request.tab
	if t.closed || t.busy || t != u.workspaceTab || t.table.result != request.result {
		return
	}
	if t.edits == nil {
		t.edits = map[int]*bufferedRow{}
	}
	id := 0
	if m.Kind == "insert" {
		t.nextInsert--
		id = t.nextInsert
	} else {
		if request.row >= len(t.editRefs) {
			return
		}
		id = t.editRefs[request.row]
	}
	e := t.edits[id]
	if e == nil {
		e = &bufferedRow{mutation: m, page: t.page.Index, fields: map[string]bool{}}
		if m.Kind != "insert" {
			e.original = append([]database.Cell(nil), request.result.Rows[request.row]...)
			e.values = append([]database.Cell(nil), e.original...)
		} else {
			e.values = make([]database.Cell, len(request.result.Columns))
		}
		e.mutation.Changes = nil
		if e.mutation.Kind == "delete" {
			e.mutation.Kind = "update"
		}
		t.edits[id] = e
		found := false
		for _, existing := range t.editOrder {
			if existing == id {
				found = true
				break
			}
		}
		if !found {
			t.editOrder = append(t.editOrder, id)
		}
	}
	if m.Kind == "delete" {
		if e.mutation.Kind == "insert" {
			delete(t.edits, id)
		} else {
			if e.mutation.Kind == "delete" {
				e.mutation.Kind = "update"
				if len(e.mutation.Changes) == 0 {
					delete(t.edits, id)
				}
			} else {
				e.mutation.Kind = "delete"
			}
		}
	} else {
		if e.mutation.Kind == "delete" {
			t.status.SetText(" Row is marked for deletion · discard changes to restore it")
			u.closeDialog()
			return
		}
		for _, c := range m.Changes {
			e.fields[c.Name] = true
			for i, name := range request.result.Columns {
				if name == c.Name {
					if c.Value == nil {
						e.values[i] = database.FormatCell(nil)
					} else {
						e.values[i] = database.FormatCell(*c.Value)
					}
				}
			}
		}
		e.mutation.Changes = nil
		for i, name := range request.result.Columns {
			value := e.values[i]
			if e.mutation.Kind == "insert" {
				if !e.fields[name] {
					continue
				}
			} else {
				old := e.original[i]
				if old.Null == value.Null && database.CellRaw(old) == database.CellRaw(value) {
					continue
				}
			}
			var ptr *string
			if !value.Null {
				v := database.CellRaw(value)
				ptr = &v
			}
			e.mutation.Changes = append(e.mutation.Changes, database.CellChange{Name: name, Value: ptr})
		}
		if e.mutation.Kind == "update" && len(e.mutation.Changes) == 0 {
			delete(t.edits, id)
		}
	}
	u.closeDialog()
	u.renderEdits(t)
	if m.Kind == "insert" {
		t.table.row = len(t.table.result.Rows) - 1
		t.table.col = 0
		t.table.ensureSelected()
	}
	u.app.SetFocus(t.table)
}
func (u *Workbench) discardEdits(t *workspaceTab) {
	t.edits = nil
	t.editOrder = nil
	u.renderEdits(t)
	t.status.SetText(" Pending changes discarded")
}
func (u *Workbench) guardEdits(t *workspaceTab, action func()) bool {
	if !t.dirty() {
		return false
	}
	modal := tview.NewModal().SetText("This tab has pending table edits. Apply them first, or discard them to continue.").AddButtons([]string{"Cancel", "Discard and continue"}).SetDoneFunc(func(_ int, label string) {
		u.closeDialog()
		if label == "Discard and continue" {
			u.discardEdits(t)
			action()
		}
	})
	u.dialog(modal, 70, 9)
	return true
}
func (u *Workbench) confirmDiscard(t *workspaceTab) {
	if !t.busy {
		u.guardEdits(t, func() { u.app.SetFocus(t.table) })
	}
}
func editStyle(style tcell.Style, kind string) tcell.Style {
	switch kind {
	case "delete":
		return style.Foreground(tcell.ColorIndianRed).StrikeThrough(true)
	case "insert":
		return style.Foreground(tcell.ColorLightGreen)
	case "update":
		return style.Foreground(tcell.ColorYellow)
	}
	return style
}
