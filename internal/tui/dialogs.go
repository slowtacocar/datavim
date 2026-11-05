package tui

import (
	"github.com/rivo/tview"
)

func (u *Workbench) showError(message string) { u.workspaceTab.showError(message) }

func center(p tview.Primitive, w, h int) tview.Primitive {
	return tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nil, 0, 1, false).AddItem(p, h, 1, true).AddItem(nil, 0, 1, false), w, 1, true).AddItem(nil, 0, 1, false)
}
func (u *Workbench) dialog(p tview.Primitive, w, h int) {
	u.dialogReturnFocus = nil
	u.closePendingEdit()
	u.columnPicker = nil
	u.closeRelationPicker()
	if picker := u.tablePicker; picker != nil {
		u.cancelPickerRefreshes(picker, true)
	}
	u.tablePicker = nil
	u.pages.RemovePage("dialog")
	u.modal = true
	sw, sh := u.screen.Size()
	u.pages.AddPage("dialog", center(p, min(w, max(20, sw-2)), min(h, max(8, sh-2))), true, true)
	u.app.SetFocus(p)
}
func (u *Workbench) closeDialog() {
	returnFocus := u.dialogReturnFocus
	u.dialogReturnFocus = nil
	u.closePendingEdit()
	column := u.columnPicker
	u.columnPicker = nil
	u.closeRelationPicker()
	if p := u.tablePicker; p != nil {
		u.cancelPickerRefreshes(p, true)
	}
	u.tablePicker = nil
	u.modal = false
	u.newTabPicker = false
	u.pages.RemovePage("dialog")
	if u.workspaceTab != nil {
		if returnFocus != nil {
			u.app.SetFocus(returnFocus)
		} else if column != nil {
			u.app.SetFocus(u.table)
		} else {
			u.app.SetFocus(u.editor)
		}
	}
	if u.appUpdate != nil {
		u.post(func() { u.showAppUpdate() })
	}
}
