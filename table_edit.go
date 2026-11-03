package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type TableEditRequest struct {
	key      string
	status   *tview.TextView
	snapshot CatalogSnapshot
	tab      *WorkspaceTab
	result   *Result
	row, col int
	kind     string
}
type InsertDraft struct {
	request *TableEditRequest
	key     PrimaryKey
	columns []ColumnMeta
	values  map[string]*string
	list    *tview.List
}

func (u *Workbench) startTableEdit(kind string) {
	tab := u.WorkspaceTab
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
	if strings.Contains(tab.db.profile.str("options"), "default_transaction_read_only=on") {
		tab.status.SetText(" This connection is configured read-only · F2 edits connection settings")
		return
	}
	r := tab.table.result
	if r == nil || len(r.Columns) == 0 {
		return
	}
	request := &TableEditRequest{tab: tab, result: r, row: tab.table.row, col: tab.table.col, kind: kind}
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
func (u *Workbench) presentTableEdit(request *TableEditRequest, s CatalogSnapshot) {
	tab := request.tab
	if tab.closed || tab != u.WorkspaceTab || tab.table.result != request.result {
		return
	}
	if s.EditError != "" {
		u.closeDialog()
		tab.status.SetText(" Editing unavailable: " + s.EditError)
		return
	}
	driver := u.config.Connections[tab.name].str("driver")
	key, columns := s.tableMetadata(*tab.saved.Table, driver)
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
		u.showInsertDraft(&InsertDraft{request: request, key: key, columns: columns, values: map[string]*string{}})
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
				u.stageTableMutation(request, TableMutation{Kind: "delete"})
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
			labels = append(labels, name+" = "+clipPreview(cellRaw(original[name]), 60))
		}
		modal := tview.NewModal().SetText("Mark this row for deletion from " + tab.saved.Table.label(driver) + "?\n\n" + strings.Join(labels, "\n")).AddButtons([]string{"Cancel", "Delete"}).SetDoneFunc(func(_ int, label string) {
			if label == "Delete" {
				u.stageTableMutation(request, TableMutation{Kind: "delete", Table: *tab.saved.Table, PrimaryKey: key.Columns, Original: original})
			} else {
				u.closeDialog()
				u.app.SetFocus(tab.table)
			}
		})
		u.dialog(modal, 76, min(14, len(labels)+7))
		return
	}
	name := request.result.Columns[request.col]
	var meta *ColumnMeta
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
	value := cellRaw(cell)
	if cell.Null {
		value = ""
	}
	u.editValueDialog(" Edit "+name+" ", value, cell.Null, meta.Nullable, func(value *string) {
		u.stageTableMutation(request, TableMutation{Kind: "update", Table: *tab.saved.Table, PrimaryKey: key.Columns, Original: original, Changes: []CellChange{{Name: name, Value: value}}})
	}, func() { u.closeDialog(); u.app.SetFocus(tab.table) })
}
func originalKey(r *Result, row int, names []string) (map[string]Cell, error) {
	indices := map[string]int{}
	for i, name := range r.Columns {
		indices[name] = i
	}
	result := map[string]Cell{}
	for _, name := range names {
		i, ok := indices[name]
		if !ok || row < 0 || row >= len(r.Rows) || i >= len(r.Rows[row]) || r.Rows[row][i].Null {
			return nil, fmt.Errorf("cannot edit: original primary-key column %s is missing or NULL", name)
		}
		result[name] = r.Rows[row][i]
	}
	return result, nil
}
func (u *Workbench) editValueDialog(title, value string, isNull, nullable bool, save func(*string), cancel func()) {
	var nullBox *tview.Checkbox
	form := tview.NewForm().AddTextArea("Value", value, 52, 4, 0, func(s string) {
		value = s
		if nullBox != nil && isNull {
			isNull = false
			nullBox.SetChecked(false)
		}
	})
	if nullable {
		form.AddCheckbox("NULL", isNull, func(v bool) { isNull = v })
		nullBox = form.GetFormItemByLabel("NULL").(*tview.Checkbox)
	}
	submit := func() {
		if isNull {
			save(nil)
		} else {
			v := value
			save(&v)
		}
	}
	form.AddButton("Stage value", submit).AddButton("Cancel", cancel)
	form.SetBorder(true).SetTitle(title + "· Ctrl+Enter stages value ")
	form.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEnter && e.Modifiers()&tcell.ModCtrl != 0 {
			submit()
			return nil
		}
		return e
	})
	u.dialog(form, 76, 14)
}
func (u *Workbench) showInsertDraft(draft *InsertDraft) {
	tab := draft.request.tab
	columns := []ColumnMeta{}
	for _, c := range draft.columns {
		if !c.Generated {
			columns = append(columns, c)
		}
	}
	draft.columns = columns
	selected := 0
	if draft.list != nil {
		selected = draft.list.GetCurrentItem()
	}
	list := tview.NewList().ShowSecondaryText(false)
	draft.list = list
	status := tview.NewTextView().SetWrap(true).SetText("Enter edits a value · omitted fields use database defaults · Ctrl+Enter stages row")
	refresh := func() {
		selected := list.GetCurrentItem()
		list.Clear()
		for _, c := range columns {
			value := "DEFAULT"
			if v, set := draft.values[c.Name]; set {
				if v == nil {
					value = "NULL"
				} else {
					value = clipPreview(cellEscaper.Replace(*v), 48)
				}
			}
			required := ""
			if !c.Nullable && !c.HasDefault {
				required = " *"
			}
			list.AddItem(tview.Escape(c.Name+required+"  ·  "+value), "", 0, nil)
		}
		if len(columns) > 0 {
			list.SetCurrentItem(min(max(0, selected), len(columns)-1))
		}
	}
	edit := func() {
		i := list.GetCurrentItem()
		if i < 0 || i >= len(columns) {
			return
		}
		c := columns[i]
		v, set := draft.values[c.Name]
		text := ""
		if set && v != nil {
			text = *v
		}
		u.editValueDialog(" New row · "+c.Name+" ", text, set && v == nil, c.Nullable, func(value *string) { draft.values[c.Name] = value; u.showInsertDraft(draft) }, func() { u.showInsertDraft(draft) })
	}
	insert := func() {
		var changes []CellChange
		for _, c := range columns {
			v, set := draft.values[c.Name]
			if !set {
				if !c.Nullable && !c.HasDefault {
					status.SetText("Enter a value for required column " + c.Name)
					return
				}
				continue
			}
			changes = append(changes, CellChange{Name: c.Name, Value: v})
		}
		u.stageTableMutation(draft.request, TableMutation{Kind: "insert", Table: *tab.saved.Table, PrimaryKey: draft.key.Columns, Changes: changes})
	}
	list.SetSelectedFunc(func(int, string, string, rune) { edit() })
	actions := tview.NewForm().AddButton("Edit value", edit).AddButton("Use default", func() {
		i := list.GetCurrentItem()
		if i >= 0 && i < len(columns) {
			delete(draft.values, columns[i].Name)
			refresh()
		}
	}).AddButton("Stage row", insert).AddButton("Cancel", func() { u.closeDialog(); u.app.SetFocus(tab.table) })
	actions.SetButtonsAlign(tview.AlignLeft)
	panel := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(list, 0, 1, true).AddItem(status, 2, 0, false).AddItem(actions, 3, 0, false)
	panel.SetBorder(true).SetTitle(" Insert row · * required ")
	panel.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEnter && e.Modifiers()&tcell.ModCtrl != 0 {
			insert()
			return nil
		}
		if e.Key() == tcell.KeyTab {
			if list.HasFocus() {
				u.app.SetFocus(actions)
			} else {
				u.app.SetFocus(list)
			}
			return nil
		}
		return e
	})
	refresh()
	if len(columns) > 0 {
		list.SetCurrentItem(min(max(0, selected), len(columns)-1))
	}
	u.dialog(panel, 90, min(26, len(columns)+8))
}
func (u *Workbench) applyTableEdits(tab *WorkspaceTab) {
	if !tab.dirty() || tab.busy || u.modal {
		return
	}
	var mutations []TableMutation
	for _, id := range tab.editOrder {
		if e := tab.edits[id]; e != nil {
			mutations = append(mutations, e.mutation)
		}
	}
	if tab.closed || tab.busy || tab != u.WorkspaceTab {
		u.closeDialog()
		return
	}
	u.closeDialog()
	u.app.SetFocus(tab.table)
	pager, db, query := tab.pager, tab.db, tab.resultQuery
	tab.busy = true
	u.updatePagerBar(tab)
	tab.status.SetText(" Applying pending edits in one transaction… · F4 cancels")
	ctx, cancel := context.WithCancel(tab.ctx)
	ctx = u.authContext(ctx, tab)
	tab.queryCancel = cancel
	u.workers.Add(1)
	tab.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer tab.workers.Done()
		if pager != nil {
			pager.Stop()
		}
		err := db.MutateBatch(ctx, mutations)
		cancel()
		u.post(func() {
			if tab.closed {
				return
			}
			tab.busy = false
			tab.queryCancel = nil
			tab.clearAuth()
			if err != nil {
				if pager != nil {
					if view, e := pager.Move(0); e == nil {
						u.showPage(tab, view)
					}
				}
				tab.status.SetText(" Apply failed; pending edits retained: " + err.Error())
				u.updatePagerBar(tab)
				return
			}
			tab.edits = nil
			tab.editOrder = nil
			tab.resultNotice = fmt.Sprintf("Applied %d pending rows", len(mutations))
			if tab.pendingTable != nil {
				u.applyPendingTableOpen(tab)
				return
			}
			if query == "" {
				query, _ = tableQuery(*tab.saved.Table, u.config.Connections[tab.name].str("driver"), strings.Join(tab.saved.Buffer.Lines, "\n"))
			}
			tab.focusResults = true
			u.executeTabQuery(tab, query)
		})
	}()
}

func (u *Workbench) storeCatalogSnapshot(key string, snapshot CatalogSnapshot) {
	for name, k := range u.catalogKeys {
		if k != key {
			continue
		}
		old, exists := u.catalogByName[name]
		if !exists || snapshot.Revision >= old.Revision {
			u.catalogByName[name] = snapshot
		}
	}
	if request := u.pendingEdit; request != nil && u.catalogKeys[request.tab.name] == key {
		request.snapshot = snapshot
		if snapshot.Auth.Waiting && request.status != nil {
			request.status.SetText("AWS sign-in required · F3 copies URL · F4 cancels\nCode: " + snapshot.Auth.Code + "\n" + snapshot.Auth.URL)
		}
		if !snapshot.FetchedAt.IsZero() {
			u.pendingEdit = nil
			u.presentTableEdit(request, snapshot)
		} else if snapshot.Err != "" {
			u.closeDialog()
			request.tab.status.SetText("Metadata unavailable: " + snapshot.Err)
		}
	}
}

func (u *Workbench) closePendingEdit() {
	if request := u.pendingEdit; request != nil && request.snapshot.Auth.Waiting {
		u.catalogs.Cancel(request.key)
	}
	u.pendingEdit = nil
}
