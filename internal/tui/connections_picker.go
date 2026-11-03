package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	appconfig "datavim/internal/config"
	"datavim/internal/theme"
	"datavim/internal/workspace"
)

func (u *Workbench) showConnections() {
	if u.busy && !u.newTabPicker {
		u.operationInProgress(u.workspaceTab)
		return
	}
	openingTab := u.newTabPicker
	choose := func(name string) {
		if openingTab {
			u.closeDialog()
			tab := u.createTab(workspace.SavedTab{Connection: name})
			u.activateTab(tab)
			u.connectTab(tab, name, "")
		} else {
			u.connect(name)
		}
	}
	list := tview.NewList().ShowSecondaryText(true)
	names := u.config.Names()
	for _, name := range names {
		name := name
		list.AddItem(name, appconfig.ProfileDetail(u.config.Connections[name]), 0, func() { choose(name) })
	}
	for i, name := range names {
		if !openingTab && name == u.name {
			list.SetCurrentItem(i)
		}
	}
	selected := func() string {
		i := list.GetCurrentItem()
		if i >= 0 && i < len(names) {
			return names[i]
		}
		return ""
	}
	buttonLabel := "Connect"
	if openingTab {
		buttonLabel = "Open tab"
	}
	actions := tview.NewForm().AddButton(buttonLabel, func() {
		if n := selected(); n != "" {
			choose(n)
		}
	}).AddButton("New", func() { u.connectionForm("") }).AddButton("Edit", func() {
		if n := selected(); n != "" {
			u.connectionForm(n)
		}
	}).AddButton("Settings", u.settings).AddButton("Close", u.closeDialog)
	actions.SetButtonsAlign(tview.AlignCenter)
	content := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(list, 0, 1, true).AddItem(actions, 3, 0, false)
	content.SetBorder(true).SetTitle(" Connections · Enter to connect · Tab for actions ").SetBorderColor(theme.FocusColor)
	if openingTab {
		content.SetTitle(" New tab · choose a connection · Enter to open ")
	}
	content.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyTab && list.HasFocus() {
			u.app.SetFocus(actions)
			return nil
		}
		if e.Key() == tcell.KeyBacktab && !list.HasFocus() {
			u.app.SetFocus(list)
			return nil
		}
		return e
	})
	u.dialog(content, 90, 20)
}
