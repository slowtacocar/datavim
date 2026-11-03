package tui

import (
	"testing"

	"github.com/rivo/tview"

	"datavim/internal/database"
	"datavim/internal/editor"
	"datavim/internal/testutil"
	"datavim/internal/workspace"
)

func TestBufferedEditsOriginalKeyRevertsPagingAndInsertCancellation(t *testing.T) {
	tab := &workspaceTab{table: newTable(), editor: editor.New(), status: tview.NewTextView(), pageInfo: tview.NewTextView(), previousPage: tview.NewButton(""), nextPage: tview.NewButton(""), saved: workspace.SavedTab{Kind: "table", Table: &database.TableName{Name: "items"}}}
	u := &Workbench{workspaceTab: tab, app: tview.NewApplication(), pages: tview.NewPages()}
	r := &database.Result{Columns: []string{"id", "name"}, Rows: [][]database.Cell{{database.FormatCell("1"), database.FormatCell("old")}}}
	r.Prepare()
	tab.page = database.PageView{Result: r}
	u.renderEdits(tab)
	stage := func(kind, name, value string) {
		req := &tableEditRequest{tab: tab, result: tab.table.result, row: 0}
		u.stageTableMutation(req, database.TableMutation{Kind: kind, Table: *tab.saved.Table, PrimaryKey: []string{"id"}, Original: map[string]database.Cell{"id": database.FormatCell("1")}, Changes: []database.CellChange{{Name: name, Value: testutil.ValuePtr(value)}}})
	}
	stage("update", "id", "new-key")
	stage("update", "name", "changed")
	e := tab.edits[0]
	if len(e.mutation.Changes) != 2 || database.CellRaw(e.mutation.Original["id"]) != "1" {
		t.Fatal("edits lost original key or previous changes")
	}
	if database.CellRaw(r.Rows[0][0]) != "1" {
		t.Fatal("pager source was modified")
	}
	tab.page = database.PageView{Index: 1, Result: &database.Result{Columns: r.Columns, RowOffset: 200, Rows: [][]database.Cell{{database.FormatCell("201"), database.FormatCell("other")}}}}
	u.renderEdits(tab)
	if tab.table.result.Rows[0][1].Text != "other" {
		t.Fatal("overlay leaked to other page")
	}
	tab.page = database.PageView{Result: r}
	u.renderEdits(tab)
	if tab.table.result.Rows[0][1].Text != "changed" {
		t.Fatal("edits lost on paging")
	}
	stage("update", "id", "1")
	stage("update", "name", "old")
	if tab.dirty() {
		t.Fatal("reverting should clear edit")
	}
	stage("update", "name", "again")
	if len(tab.editOrder) != 1 {
		t.Fatal("restaging duplicates mutation order")
	}
	u.discardEdits(tab)
	if tab.table.result.Rows[0][1].Text != "old" {
		t.Fatal("discard failed")
	}
	stage("insert", "name", "DEFAULT")
	if len(tab.edits[-1].mutation.Changes) != 1 {
		t.Fatal("literal DEFAULT confused with omitted field")
	}
	tab.table.row = 1
	u.stageTableMutation(&tableEditRequest{tab: tab, result: tab.table.result, row: 1}, database.TableMutation{Kind: "delete"})
	if tab.dirty() || len(tab.table.result.Rows) != 1 {
		t.Fatal("deleting inserted row should cancel insertion")
	}
}
