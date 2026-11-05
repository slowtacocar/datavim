package tui

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"

	"datavim/internal/database"
)

type tableEditRequest struct {
	key      string
	status   *tview.TextView
	snapshot database.CatalogSnapshot
	tab      *workspaceTab
	result   *database.Result
	row, col int
	kind     string
	pasted   *string
}

func (u *Workbench) startTableEdit(kind string) {
	u.requestTableEdit(kind, nil)
}
func (u *Workbench) requestTableEdit(kind string, pasted *string) {
	tab := u.workspaceTab
	if u.modal || !tab.table.HasFocus() {
		return
	}
	if !tab.isTable() {
		tab.status.SetText(" Editing is available only in table tabs · Ctrl+Space opens a table")
		return
	}
	if tab.busy || tab.db == nil {
		tab.status.SetText(" Wait for this table's current operation before editing")
		return
	}
	if strings.Contains(tab.db.Profile().Str("options"), "default_transaction_read_only=on") {
		tab.status.SetText(" This connection is configured read-only · F2 edits connection settings")
		return
	}
	r := tab.table.result
	if r == nil || len(r.Columns) == 0 {
		return
	}
	request := &tableEditRequest{tab: tab, result: r, row: tab.table.row, col: tab.table.col, kind: kind, pasted: pasted}
	if kind != "insert" && (request.row < 0 || request.row >= len(r.Rows) || request.col < 0 || request.col >= len(r.Columns)) {
		return
	}
	if s, ok := u.catalogByName[tab.name]; ok && !s.FetchedAt.IsZero() {
		u.presentTableEdit(request, s)
		return
	}
	text := tview.NewTextView().SetText("Loading primary-key metadata…\nEsc cancels.")
	text.SetBorder(true).SetTitle(" Table editing ")
	u.dialog(text, 60, 7)
	request.status = text
	u.pendingEdit = request
	u.ensureCatalog(tab.name, false)
}
func (u *Workbench) presentTableEdit(request *tableEditRequest, s database.CatalogSnapshot) {
	tab := request.tab
	if tab.closed || tab != u.workspaceTab || tab.table.result != request.result {
		return
	}
	if s.EditError != "" {
		u.closeDialog()
		tab.status.SetText(" Editing unavailable: " + s.EditError)
		return
	}
	driver := u.config.Connections[tab.name].Str("driver")
	key, columns := s.TableMetadata(*tab.saved.Table, driver)
	if len(key.Columns) == 0 {
		u.closeDialog()
		tab.status.SetText(" This table has no primary key · editing is disabled")
		return
	}
	for i := range columns {
		for _, name := range key.Columns {
			if columns[i].Name == name {
				columns[i].Nullable = false
			}
		}
	}
	if request.kind == "insert" {
		u.stageTableMutation(request, database.TableMutation{Kind: "insert", Table: *tab.saved.Table, PrimaryKey: key.Columns})
		for i, name := range tab.table.result.Columns {
			for _, c := range columns {
				if c.Name == name && !c.Generated {
					tab.table.col = i
					tab.table.ensureSelected()
					return
				}
			}
		}
		return
	}
	source := request.result
	if request.row < len(tab.editRefs) {
		if e := tab.edits[tab.editRefs[request.row]]; e != nil {
			if e.mutation.Kind == "delete" && request.kind != "delete" {
				u.closeDialog()
				tab.status.SetText(" Row is marked for deletion")
				return
			}
			if e.mutation.Kind == "insert" && request.kind == "delete" {
				u.stageTableMutation(request, database.TableMutation{Kind: "delete"})
				return
			}
			if e.mutation.Kind != "insert" {
				source = cloneResult(request.result)
				source.Rows[request.row] = e.original
			}
		}
	}
	original, err := originalKey(source, request.row, key.Columns)
	if request.row < len(tab.editRefs) {
		if e := tab.edits[tab.editRefs[request.row]]; e != nil && e.mutation.Kind == "insert" {
			err = nil
		}
	}
	if err != nil {
		u.closeDialog()
		tab.status.SetText(err.Error())
		return
	}
	if request.kind == "delete" {
		var labels []string
		for _, name := range key.Columns {
			labels = append(labels, name+" = "+clipPreview(database.CellRaw(original[name]), 60))
		}
		modal := tview.NewModal().SetText("Mark this row for deletion from " + tab.saved.Table.Label(driver) + "?\n\n" + strings.Join(labels, "\n")).AddButtons([]string{"Cancel", "Delete"}).SetDoneFunc(func(_ int, label string) {
			if label == "Delete" {
				u.stageTableMutation(request, database.TableMutation{Kind: "delete", Table: *tab.saved.Table, PrimaryKey: key.Columns, Original: original})
			} else {
				u.closeDialog()
				u.app.SetFocus(tab.table)
			}
		})
		u.dialog(modal, 76, min(14, len(labels)+7))
		return
	}
	name := request.result.Columns[request.col]
	var meta *database.ColumnMeta
	for i := range columns {
		if columns[i].Name == name {
			meta = &columns[i]
			break
		}
	}
	if meta == nil || meta.Generated {
		u.closeDialog()
		tab.status.SetText(" This column cannot be edited")
		return
	}
	cell := request.result.Rows[request.row][request.col]
	value := database.CellRaw(cell)
	if cell.Null {
		value = ""
	}
	if request.row < len(tab.editRefs) {
		if pending := tab.edits[tab.editRefs[request.row]]; pending != nil && pending.mutation.Kind == "insert" && !pending.fields[name] {
			value = ""
		}
	}
	if request.pasted != nil {
		u.stageTableMutation(request, database.TableMutation{Kind: "update", Table: *tab.saved.Table, PrimaryKey: key.Columns, Original: original, Changes: []database.CellChange{{Name: name, Value: request.pasted}}})
		return
	}
	u.editValueDialog(" Edit "+name+" ", value, cell.Null, meta.Nullable, func(value *string) {
		u.stageTableMutation(request, database.TableMutation{Kind: "update", Table: *tab.saved.Table, PrimaryKey: key.Columns, Original: original, Changes: []database.CellChange{{Name: name, Value: value}}})
	}, func() { u.closeDialog(); u.app.SetFocus(tab.table) })
}
func originalKey(r *database.Result, row int, names []string) (map[string]database.Cell, error) {
	indices := map[string]int{}
	for i, name := range r.Columns {
		indices[name] = i
	}
	result := map[string]database.Cell{}
	for _, name := range names {
		i, ok := indices[name]
		if !ok || row < 0 || row >= len(r.Rows) || i >= len(r.Rows[row]) || r.Rows[row][i].Null {
			return nil, fmt.Errorf("cannot edit: original primary-key column %s is missing or NULL", name)
		}
		result[name] = r.Rows[row][i]
	}
	return result, nil
}
