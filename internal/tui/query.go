package tui

import (
	"context"
	"fmt"
	"strings"

	"datavim/internal/database"
)

func (u *Workbench) runQuery() {
	tab := u.workspaceTab
	if tab.busy {
		u.operationInProgress(tab)
		return
	}
	if !tab.editor.Ready() {
		return
	}
	if tab.db == nil && tab.name == "" {
		u.showConnections()
		return
	}
	snapshot, err := tab.editor.Snapshot()
	if err != nil {
		tab.showError(err.Error())
		return
	}
	tab.setBuffer(snapshot)
	u.queueWorkspaceSave()
	query := strings.TrimSpace(strings.Join(snapshot.Lines, "\n"))
	if tab.isTable() {
		profile := u.config.Connections[tab.name]
		query, err = database.TableQuery(*tab.saved.Table, profile.Str("driver"), query)
		if err != nil {
			tab.showError(err.Error())
			return
		}
	}
	if query == "" {
		tab.status.SetText(" Buffer is empty")
		return
	}
	if tab.db == nil {
		u.connectTab(tab, tab.name, query)
		return
	}
	u.executeTabQuery(tab, query)
}
func (u *Workbench) executeTabQuery(tab *workspaceTab, query string) {
	if u.guardEdits(tab, func() { u.executeTabQuery(tab, query) }) {
		return
	}
	tab.busy = true
	tab.status.SetText(" Running query… · F4 cancels this tab")
	ctx, cancel := context.WithCancel(tab.ctx)
	ctx = u.authContext(ctx, tab)
	tab.auth = database.AuthProgress{}
	tab.queryCancel = cancel
	db, old, size := tab.db, tab.pager, u.config.PageSize
	tab.pager = nil
	u.updatePagerBar(tab)
	u.workers.Add(1)
	tab.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer tab.workers.Done()
		old.Close()
		pager, view, err := db.StartQuery(ctx, query, size)
		if pager != nil {
			pager.CleanupWith(tab.ctx, cancel)
		}
		if err != nil {
			cancel()
		}
		if tab.ctx.Err() != nil {
			pager.Close()
			return
		}
		u.post(func() {
			if tab.closed {
				u.disposePager(pager)
				return
			}
			tab.unread = tab != u.workspaceTab
			if err != nil {
				if tab.resultNotice != "" {
					err = fmt.Errorf("%s; refresh failed: %w", tab.resultNotice, err)
					tab.resultNotice = ""
				}
				u.operationError(tab, err, "Query")
				u.updatePagerBar(tab)
				return
			}
			tab.pager = pager
			tab.resultQuery = query
			tab.busy = false
			defer u.applyPendingTableOpen(tab)
			tab.queryCancel = nil
			tab.clearAuth()
			u.showPage(tab, view)
			if tab.resultNotice != "" {
				tab.status.SetText(" " + tab.resultNotice + " ·" + tab.status.GetText(false))
				tab.resultNotice = ""
			}
			if tab.focusResults && tab == u.workspaceTab && !u.modal {
				u.app.SetFocus(tab.table)
				tab.focusResults = false
			}
		})
	}()
}
func (u *Workbench) disposePager(p *database.QueryPager) {
	if p == nil {
		return
	}
	u.workers.Add(1)
	go func() { defer u.workers.Done(); p.Close() }()
}
