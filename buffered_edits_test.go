package main

import (
	"github.com/rivo/tview"
	"testing"
)

func TestBufferedEditsOriginalKeyRevertsPagingAndInsertCancellation(t *testing.T) {
	tab := &WorkspaceTab{table: newTable(), editor: newEditor(), status: tview.NewTextView(), pageInfo: tview.NewTextView(), previousPage: tview.NewButton(""), nextPage: tview.NewButton(""), saved: SavedTab{Kind: "table", Table: &TableName{Name: "items"}}}
	u := &Workbench{WorkspaceTab: tab, app: tview.NewApplication(), pages: tview.NewPages()}
	r := &Result{Columns: []string{"id", "name"}, Rows: [][]Cell{{formatCell("1"), formatCell("old")}}}
	r.prepare()
	tab.page = PageView{Result: r}
	u.renderEdits(tab)
	stage := func(kind, name, value string) {
		req := &TableEditRequest{tab: tab, result: tab.table.result, row: 0}
		u.stageTableMutation(req, TableMutation{Kind: kind, Table: *tab.saved.Table, PrimaryKey: []string{"id"}, Original: map[string]Cell{"id": formatCell("1")}, Changes: []CellChange{{Name: name, Value: valuePtr(value)}}})
	}
	stage("update", "id", "new-key")
	stage("update", "name", "changed")
	e := tab.edits[0]
	if len(e.mutation.Changes) != 2 || cellRaw(e.mutation.Original["id"]) != "1" {
		t.Fatal("edits lost original key or previous changes")
	}
	if cellRaw(r.Rows[0][0]) != "1" {
		t.Fatal("pager source was modified")
	}
	tab.page = PageView{Index: 1, Result: &Result{Columns: r.Columns, RowOffset: 200, Rows: [][]Cell{{formatCell("201"), formatCell("other")}}}}
	u.renderEdits(tab)
	if tab.table.result.Rows[0][1].Text != "other" {
		t.Fatal("overlay leaked to other page")
	}
	tab.page = PageView{Result: r}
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
	u.stageTableMutation(&TableEditRequest{tab: tab, result: tab.table.result, row: 1}, TableMutation{Kind: "delete"})
	if tab.dirty() || len(tab.table.result.Rows) != 1 {
		t.Fatal("deleting inserted row should cancel insertion")
	}
}
