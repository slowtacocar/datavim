package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
)

type insertDraft struct {
	request *tableEditRequest
	key     database.PrimaryKey
	columns []database.ColumnMeta
	values  map[string]*string
	list    *tview.List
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
func (u *Workbench) showInsertDraft(draft *insertDraft) {
	tab := draft.request.tab
	columns := []database.ColumnMeta{}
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
					value = clipPreview(database.CellEscaper.Replace(*v), 48)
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
		var changes []database.CellChange
		for _, c := range columns {
			v, set := draft.values[c.Name]
			if !set {
				if !c.Nullable && !c.HasDefault {
					status.SetText("Enter a value for required column " + c.Name)
					return
				}
				continue
			}
			changes = append(changes, database.CellChange{Name: c.Name, Value: v})
		}
		u.stageTableMutation(draft.request, database.TableMutation{Kind: "insert", Table: *tab.saved.Table, PrimaryKey: draft.key.Columns, Changes: changes})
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
