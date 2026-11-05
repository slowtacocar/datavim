package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func (u *Workbench) key(event *tcell.EventKey) *tcell.EventKey {
	event = normalizeNavigationKey(event)
	if delta := tabCycleDirection(event); delta != 0 && (!u.modal || u.tablePicker != nil || u.relationPicker != nil || u.columnPicker != nil) {
		if u.tablePicker != nil || u.relationPicker != nil || u.columnPicker != nil {
			u.closeDialog()
		}
		u.cycleTab(delta)
		return nil
	}
	if event.Key() == tcell.KeyCtrlQ || event.Key() == tcell.KeyRune && event.Rune() == 'q' && event.Modifiers()&tcell.ModCtrl != 0 {
		for _, tab := range u.tabs {
			if tab.dirty() {
				u.activateTab(tab)
				u.guardEdits(tab, func() {})
				return nil
			}
		}
		u.app.Stop()
		return nil
	}
	if event.Key() == tcell.KeyF2 {
		u.showConnections()
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyF1 {
		u.showHelp()
		return nil
	}
	if !u.modal {
		if u.table.HasFocus() && (event.Key() == tcell.KeyCtrlF || event.Key() == tcell.KeyRune && event.Rune() == 'f' && event.Modifiers()&tcell.ModCtrl != 0) {
			u.showColumnPicker()
			return nil
		}
		if event.Key() == tcell.KeyCtrlSpace || event.Key() == tcell.KeyRune && event.Rune() == ' ' && event.Modifiers()&tcell.ModCtrl != 0 {
			u.showTablePicker()
			return nil
		}
		if event.Key() == tcell.KeyCtrlT || event.Key() == tcell.KeyRune && event.Rune() == 't' && event.Modifiers()&tcell.ModCtrl != 0 {
			u.newTab()
			return nil
		}
		if event.Key() == tcell.KeyF8 {
			u.closeTab(u.workspaceTab)
			return nil
		}

	}

	if event.Key() == tcell.KeyEscape && u.modal {
		u.closeDialog()
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyEnter && event.Modifiers()&tcell.ModShift != 0 && event.Modifiers()&tcell.ModCtrl == 0 && u.table.HasFocus() {
		u.showRelations()
		return nil
	}
	if !u.modal && u.table.HasFocus() {
		if event.Key() == tcell.KeyEnter && event.Modifiers() == tcell.ModNone {
			u.startTableEdit("update")
			return nil
		}
		if event.Key() == tcell.KeyDelete {
			u.startTableEdit("delete")
			return nil
		}
		if event.Key() == tcell.KeyInsert || event.Key() == tcell.KeyRune && event.Rune() == 'a' && event.Modifiers() == tcell.ModNone {
			u.startTableEdit("insert")
			return nil
		}
	}

	if event.Key() == tcell.KeyF4 {
		if request := u.pendingEdit; request != nil {
			u.catalogs.Cancel(request.key)
			return nil
		}
		if p := u.relationPicker; p != nil {
			u.catalogs.Cancel(p.key)
			return nil
		}
		if p := u.tablePicker; p != nil {
			u.cancelPickerRefreshes(p, false)
			return nil
		}
		if u.queryCancel != nil {
			u.queryCancel()
			u.status.SetText(" Cancelling…")
		} else if !u.busy && u.pager != nil && u.page.More {
			u.stopResults(u.workspaceTab)
		}
		return nil
	}
	if event.Key() == tcell.KeyF3 && u.pendingEdit != nil {
		if url := u.pendingEdit.snapshot.Auth.URL; url != "" {
			u.screen.SetClipboard([]byte(url))
		}
		return nil
	}
	if event.Key() == tcell.KeyF3 && u.relationPicker != nil {
		if url := u.relationPicker.snapshot.Auth.URL; url != "" {
			u.screen.SetClipboard([]byte(url))
		}
		return nil
	}
	if event.Key() == tcell.KeyF3 && u.tablePicker != nil {
		if c := u.tablePicker.authConnection(); c != nil {
			u.screen.SetClipboard([]byte(c.snapshot.Auth.URL))
		}
		return nil
	}
	if event.Key() == tcell.KeyF3 && u.auth.Waiting {
		u.copyAuthURL(u.workspaceTab)
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyF6 {
		u.applyTableEdits(u.workspaceTab)
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyF7 {
		u.confirmDiscard(u.workspaceTab)
		return nil
	}
	if event.Key() == tcell.KeyF5 {
		if !u.modal {
			u.runQuery()
		}
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyEnter && event.Modifiers()&tcell.ModCtrl != 0 {
		u.runQuery()
		return nil
	}
	if event.Key() == tcell.KeyCtrlC {
		if !u.modal {
			if u.editor.HasFocus() {
				u.editor.InputHandler()(event, func(tview.Primitive) {})
			} else if u.table.HasFocus() {
				u.table.copyCell()
			}
		}
		return nil
	}
	return event
}
