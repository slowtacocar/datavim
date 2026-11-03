package tui

import (
	"context"
	"errors"
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
)

func (u *Workbench) initAuthPane(tab *workspaceTab) {
	tab.authText = tview.NewTextView().SetScrollable(true).SetWrap(true).SetWordWrap(false)
	tab.authText.SetBorder(true).SetTitle(" AWS sign-in ")
	actions := tview.NewForm().AddButton("Copy URL", func() { u.copyAuthURL(tab) }).AddButton("Copy code", func() {
		if tab.auth.Code != "" {
			u.screen.SetClipboard([]byte(tab.auth.Code))
			tab.status.SetText(" Sign-in code copied · waiting for browser approval · F4 cancels")
		}
	}).AddButton("Cancel sign-in", func() {
		if tab.queryCancel != nil {
			tab.queryCancel()
			tab.status.SetText(" Cancelling sign-in…")
		}
	})
	actions.SetButtonsAlign(tview.AlignLeft)
	tab.authText.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyTab:
			u.app.SetFocus(actions)
			return nil
		case tcell.KeyCtrlK:
			u.app.SetFocus(tab.editor)
			return nil
		}
		return event
	})
	panel := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(tab.authText, 0, 1, true).AddItem(actions, 3, 0, false)
	panel.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyBacktab && !tab.authText.HasFocus() {
			u.app.SetFocus(tab.authText)
			return nil
		}
		return event
	})
	tab.results.AddPage("auth", panel, true, false)
}
func (u *Workbench) authContext(ctx context.Context, tab *workspaceTab) context.Context {
	return database.WithAuthProgress(ctx, func(progress database.AuthProgress) {
		u.post(func() {
			if tab.closed || ctx.Err() != nil || !tab.busy {
				return
			}
			if !tab.auth.Waiting {
				page, _ := tab.results.GetFrontPage()
				if page != "auth" {
					tab.authPreviousPage = page
				}
			}
			tab.auth = progress
			if progress.Waiting {
				tab.unread = tab != u.workspaceTab
				tab.layout.ResizeItem(tab.editor, 0, 1).ResizeItem(tab.results, 0, 3)
				message := ""
				if progress.Code != "" {
					message += "Device code: " + progress.Code + "\n"
				}
				if progress.URL != "" {
					message += progress.URL + "\n"
				}
				message += fmt.Sprintf("\nAWS profile: %s\n%s\n", progress.Profile, progress.Message)
				message += "After approval, this tab will connect automatically.\nF3 copies the URL · F4 cancels sign-in.\n\n" + progress.Output
				tab.authText.SetText(message)
				tab.results.SwitchToPage("auth")
				tab.status.SetText(" Waiting for AWS sign-in · open the URL below · F3 copies URL · F4 cancels")
			} else {
				tab.status.SetText(" " + progress.Message)
				tab.authText.SetText(progress.Message)
			}
		})
	})
}
func (u *Workbench) copyAuthURL(tab *workspaceTab) {
	if tab.auth.URL != "" {
		u.screen.SetClipboard([]byte(tab.auth.URL))
		tab.status.SetText(" Sign-in URL copied · waiting for browser approval · F4 cancels")
	}
}
func (u *Workbench) operationInProgress(tab *workspaceTab) {
	if tab.auth.Waiting {
		tab.results.SwitchToPage("auth")
		tab.status.SetText(" Waiting for AWS sign-in · open the URL below · F3 copies URL · F4 cancels")
	} else {
		tab.status.SetText(" An operation is already running in this tab · F4 cancels")
	}
}
func (u *Workbench) operationError(tab *workspaceTab, err error, operation string) {
	if p := u.columnPicker; p != nil && p.tab == tab {
		u.closeDialog()
	}
	tab.busy = false
	defer u.applyPendingTableOpen(tab)
	tab.queryCancel = nil
	wasAuth := tab.auth.Waiting
	tab.clearAuth()
	if errors.Is(err, context.Canceled) {
		page := tab.authPreviousPage
		if page == "" {
			page = "table"
		}
		if current, _ := tab.results.GetFrontPage(); current == "auth" {
			tab.results.SwitchToPage(page)
		}
		if wasAuth {
			tab.status.SetText(" AWS sign-in cancelled · F2 reconnects this tab")
		} else {
			tab.status.SetText(" " + operation + " cancelled")
		}
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		tab.showError(operation + " timed out. Reconnect with F2 to try again.")
		return
	}
	if operation == "Connection" {
		tab.showError("Connection failed: " + err.Error() + "\n\nF2 opens Connections to edit or retry.")
	} else {
		tab.showError(err.Error())
	}
}
func (tab *workspaceTab) clearAuth() {
	tab.auth = database.AuthProgress{}
	tab.restoreLayout()
}
