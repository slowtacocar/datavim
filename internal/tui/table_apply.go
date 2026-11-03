package tui

import (
	"context"
	"fmt"
	"strings"

	"datavim/internal/database"
)

func (u *Workbench) applyTableEdits(tab *workspaceTab) {
	if !tab.dirty() || tab.busy || u.modal {
		return
	}
	var mutations []database.TableMutation
	for _, id := range tab.editOrder {
		if e := tab.edits[id]; e != nil {
			mutations = append(mutations, e.mutation)
		}
	}
	if tab.closed || tab.busy || tab != u.workspaceTab {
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
				query, _ = database.TableQuery(*tab.saved.Table, u.config.Connections[tab.name].Str("driver"), strings.Join(tab.saved.Buffer.Lines, "\n"))
			}
			tab.focusResults = true
			u.executeTabQuery(tab, query)
		})
	}()
}
