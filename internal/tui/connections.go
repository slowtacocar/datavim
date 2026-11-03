package tui

import (
	"context"
	"time"

	"datavim/internal/database"
)

func (u *Workbench) connect(name string) { u.connectTab(u.workspaceTab, name, "") }
func (u *Workbench) connectTab(tab *workspaceTab, name, pendingQuery string) {
	if u.guardEdits(tab, func() { u.connectTab(tab, name, pendingQuery) }) {
		return
	}
	if tab.isTable() && name != tab.name {
		u.closeDialog()
		u.openTableTab(name, *tab.saved.Table, nil)
		return
	}
	if tab.busy || tab.closed {
		return
	}
	profile, ok := u.config.Connections[name]
	if !ok {
		tab.showError("Saved connection no longer exists: " + name + "\nF2 opens Connections to select another.")
		return
	}
	if tab == u.workspaceTab {
		u.closeDialog()
	}
	tab.busy = true
	tab.status.SetText(" Connecting to " + name + "… complete browser sign-in if prompted")
	limit := u.config.RowLimit
	ctx, cancel := context.WithTimeout(tab.ctx, 10*time.Minute)
	ctx = u.authContext(ctx, tab)
	tab.auth = database.AuthProgress{}
	tab.queryCancel = cancel
	u.workers.Add(1)
	tab.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer tab.workers.Done()
		candidate, err := u.connector(ctx, profile, limit)
		cancel()
		if tab.ctx.Err() != nil {
			if candidate != nil {
				candidate.Close()
			}
			return
		}
		u.post(func() {
			if tab.closed {
				if candidate != nil {
					u.disposeDatabase(candidate)
				}
				return
			}
			if err != nil {
				u.operationError(tab, err, "Connection")
				return
			}
			tab.busy = false
			defer u.applyPendingTableOpen(tab)
			tab.queryCancel = nil
			tab.clearAuth()
			old := tab.db
			oldPager := tab.pager
			tab.pager = nil
			tab.page = database.PageView{}
			u.updatePagerBar(tab)
			tab.db = candidate
			if old != nil {
				u.workers.Add(1)
				go func() { defer u.workers.Done(); oldPager.Close(); old.Close() }()
			}
			tab.name = name
			tab.saved.Connection = name
			tab.table.SetResult(nil)
			tab.results.SwitchToPage("table")
			tab.status.SetText(" Connected · " + name)
			u.ensureCatalog(name, false)
			u.queueWorkspaceSave()
			if tab == u.workspaceTab {
				u.refreshTitle()
				if !u.modal {
					u.app.SetFocus(tab.editor)
				}
			}
			if tab.pendingTable != nil {
				u.applyPendingTableOpen(tab)
				return
			}
			if pendingQuery != "" {
				u.executeTabQuery(tab, pendingQuery)
			}
		})
	}()
}
func (u *Workbench) disposeDatabase(db *database.Database) {
	u.workers.Add(1)
	go func() { defer u.workers.Done(); db.Close() }()
}
