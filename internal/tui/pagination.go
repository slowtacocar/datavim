package tui

import (
	"fmt"
	"strconv"

	"datavim/internal/database"
)

func (u *Workbench) updatePagerBar(tab *workspaceTab) {
	if tab.applyEdits != nil {
		tab.applyEdits.SetDisabled(!tab.dirty() || tab.busy)
		tab.discardEdits.SetDisabled(!tab.dirty() || tab.busy)
	}
	active := tab.pager != nil && !tab.busy
	tab.previousPage.SetDisabled(!active || !tab.page.Previous)
	tab.nextPage.SetDisabled(!active || !tab.page.Next)
	if tab.pager == nil {
		tab.pageInfo.SetText("")
		return
	}
	v := tab.page
	label := fmt.Sprintf(" Page %d · %s fetched", v.Index+1, formatCount(v.Loaded))
	if v.Complete {
		label = fmt.Sprintf(" Page %d · %s rows total", v.Index+1, formatCount(v.Loaded))
	}
	tab.pageInfo.SetText(label)
}
func (u *Workbench) showPage(tab *workspaceTab, v database.PageView) {
	tab.page = v

	left, col := tab.table.left, tab.table.col
	if p := u.columnPicker; p != nil && p.tab == tab {
		u.closeDialog()
	}
	tab.table.SetResult(v.Result)
	u.renderEdits(tab)
	tab.table.left, tab.table.col = left, col
	tab.results.SwitchToPage("table")
	r := v.Result
	message := fmt.Sprintf(" Rows %s–%s · %.3fs · [ / ] previous / next page", formatCount(r.RowOffset+1), formatCount(r.RowOffset+len(r.Rows)), r.Elapsed.Seconds())
	if len(r.Rows) == 0 {
		message = " 0 rows"
	}
	if len(r.Columns) == 0 {
		message = " Statement completed"
		if r.Affected >= 0 {
			message = fmt.Sprintf(" %d rows affected", r.Affected)
		}
	}
	tab.status.SetText(message)
	if tab.dirty() {
		u.renderEdits(tab)
	}
	u.updatePagerBar(tab)
}
func (u *Workbench) movePage(tab *workspaceTab, delta int) {
	if tab.closed || tab.busy || tab.pager == nil || delta > 0 && !tab.page.Next || delta < 0 && !tab.page.Previous {
		return
	}
	tab.busy = true
	pager := tab.pager
	tab.queryCancel = pager.CancelFetch
	tab.status.SetText(" Fetching page… · F4 cancels")
	u.updatePagerBar(tab)
	u.workers.Add(1)
	tab.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer tab.workers.Done()
		view, err := pager.Move(delta)
		if err != nil {
			view, _ = pager.Move(0)
		}
		u.post(func() {
			if tab.closed {
				return
			}
			tab.busy = false
			defer u.applyPendingTableOpen(tab)
			tab.queryCancel = nil
			tab.unread = tab != u.workspaceTab
			if view.Result != nil {
				u.showPage(tab, view)
			}
			if err != nil {
				tab.status.SetText(" Page fetch stopped: " + err.Error() + " · cached pages remain available; run again to restart")
			}
			u.updatePagerBar(tab)
		})
	}()
}
func (u *Workbench) stopResults(tab *workspaceTab) {
	tab.busy = true
	p := tab.pager
	tab.status.SetText(" Stopping result stream…")
	u.updatePagerBar(tab)
	u.workers.Add(1)
	tab.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer tab.workers.Done()
		p.Stop()
		view, err := p.Move(0)
		u.post(func() {
			if tab.closed {
				return
			}
			tab.busy = false
			defer u.applyPendingTableOpen(tab)
			if err == nil {
				u.showPage(tab, view)
			}
			tab.status.SetText(" Result stream stopped · cached pages remain available; run again to restart")
			u.updatePagerBar(tab)
		})
	}()
}
func formatCount(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
