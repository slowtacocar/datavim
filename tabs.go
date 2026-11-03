package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type WorkspaceTab struct {
	edits                         map[int]*BufferedRow
	editOrder, editRefs           []int
	nextInsert                    int
	applyEdits, discardEdits      *tview.Button
	saved                         SavedTab
	preview                       [2]string
	editor                        *Editor
	table                         *VirtualTable
	results                       *tview.Pages
	errors, status                *tview.TextView
	authText                      *tview.TextView
	auth                          AuthProgress
	authPreviousPage              string
	layout                        *tview.Flex
	pager                         *QueryPager
	resultQuery                   string
	resultNotice                  string
	page                          PageView
	pageInfo                      *tview.TextView
	previousPage, nextPage        *tview.Button
	pendingTable                  *tableOpenRequest
	focusResults                  bool
	db                            *Database
	name                          string
	busy, started, closed, unread bool
	queryCancel                   context.CancelFunc
	ctx                           context.Context
	cancel                        context.CancelFunc
	workers                       sync.WaitGroup
}

func (t *WorkspaceTab) showError(message string) {
	t.errors.SetText(message).ScrollToBeginning()
	t.results.SwitchToPage("error")
	t.status.SetText(" Error · F2 Connections · edit the query and run again")
}
func (t *WorkspaceTab) label() string {
	if t.isTable() {
		return t.saved.Table.label("")
	}
	if t.saved.Buffer.Filename != "" {
		return filepath.Base(t.saved.Buffer.Filename)
	}
	return t.saved.Title
}
func (u *Workbench) createTab(saved SavedTab) *WorkspaceTab {
	if saved.ID == "" {
		id := make([]byte, 12)
		rand.Read(id)
		saved.ID = hex.EncodeToString(id)
	}
	if saved.Kind == "table" && saved.Table != nil && saved.Title == "" {
		saved.Title = saved.Table.Name
	}
	if saved.Title == "" {
		u.nextTab++
		saved.Title = fmt.Sprintf("Query %d", u.nextTab)
	} else {
		var n int
		if _, err := fmt.Sscanf(saved.Title, "Query %d", &n); err == nil && n > u.nextTab {
			u.nextTab = n
		}
	}
	if len(saved.Buffer.Lines) == 0 {
		saved.Buffer.Lines = []string{""}
	}
	ctx, cancel := context.WithCancel(u.ctx)
	t := &WorkspaceTab{saved: saved, editor: newEditor(), table: newTable(), name: saved.Connection, ctx: ctx, cancel: cancel}
	if t.isTable() {
		t.editor.SetTitle(" Filter · WHERE / ORDER BY ")
		t.table.SetTitle(" Results · Shift+Enter related rows ")
	}
	t.editor.initial = saved.Buffer
	t.setBuffer(saved.Buffer)
	t.status = tview.NewTextView().SetText(" Ready · Ctrl+Enter / F5 runs the buffer")
	if t.name != "" {
		t.status.SetText(" Selected · " + t.name + " · run a query to connect")
	}
	t.errors = tview.NewTextView().SetScrollable(true).SetWrap(true).SetWordWrap(true).SetTextColor(tcell.NewHexColor(0xf1a1a9))
	t.errors.SetBorder(true).SetTitle(" Error ")
	t.errors.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlK {
			u.app.SetFocus(t.editor)
			return nil
		}
		return event
	})
	t.pageInfo = tview.NewTextView()
	t.previousPage = tview.NewButton("← Previous").SetSelectedFunc(func() { u.movePage(t, -1) })
	t.nextPage = tview.NewButton("Next →").SetSelectedFunc(func() { u.movePage(t, 1) })
	t.previousPage.SetDisabled(true)
	t.nextPage.SetDisabled(true)
	pagerBar := tview.NewFlex().AddItem(t.previousPage, 14, 0, false).AddItem(t.pageInfo, 0, 1, false).AddItem(t.nextPage, 10, 0, false)
	if t.isTable() {
		t.applyEdits = tview.NewButton("Apply · F6").SetSelectedFunc(func() { u.applyTableEdits(t) })
		t.discardEdits = tview.NewButton("Discard · F7").SetSelectedFunc(func() { u.confirmDiscard(t) })
		t.applyEdits.SetDisabled(true)
		t.discardEdits.SetDisabled(true)
		pagerBar.AddItem(t.applyEdits, 12, 0, false).AddItem(t.discardEdits, 14, 0, false)
	}
	tablePane := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(pagerBar, 1, 0, false).AddItem(t.table, 0, 1, true)
	t.results = tview.NewPages().AddPage("table", tablePane, true, true).AddPage("error", t.errors, true, false)
	u.initAuthPane(t)
	t.layout = tview.NewFlex().SetDirection(tview.FlexRow).AddItem(t.editor, 0, 3, true).AddItem(t.status, 1, 0, false).AddItem(t.results, 0, 2, false)
	t.restoreLayout()
	t.editor.redraw = func() {
		select {
		case u.redraws <- struct{}{}:
		default:
		}
	}
	t.editor.changed = func(buffer BufferSnapshot) {
		u.post(func() {
			if !t.closed && buffer.Revision >= t.saved.Buffer.Revision {
				t.setBuffer(buffer)
				u.queueWorkspaceSave()
			}
		})
	}
	t.editor.results = func() {
		u.post(func() {
			if !u.modal && u.WorkspaceTab == t {
				u.app.SetFocus(t.results)
			}
		})
	}
	t.editor.clipboard = func(text string) { u.post(func() { u.screen.SetClipboard([]byte(text)) }) }
	t.editor.exited = func() {
		u.post(func() {
			if !t.closed {
				u.closeTab(t)
			}
		})
	}
	t.table.onCopy = func(text string) {
		u.screen.SetClipboard([]byte(text))
		t.status.SetText(" Cell copied to terminal clipboard · y / Ctrl+C copies selected cell")
	}
	t.table.onPage = func(delta int) { u.movePage(t, delta) }
	t.table.onFocusEditor = func() { u.app.SetFocus(t.editor) }
	u.tabs = append(u.tabs, t)
	u.tabPages.AddPage(saved.ID, t.layout, true, false)
	return t
}
func (u *Workbench) refreshTitle() {
	if u.WorkspaceTab == nil {
		return
	}
	u.title.SetText(" datavim / " + u.WorkspaceTab.label())
}
func (u *Workbench) captureTab(t *WorkspaceTab) {
	if t.editor.Ready() {
		if snapshot, err := t.editor.Snapshot(); err == nil {
			t.setBuffer(snapshot)
		}
	}
}
func (u *Workbench) activateTab(t *WorkspaceTab) {
	if t == nil || t.closed {
		return
	}
	if u.WorkspaceTab != nil && u.WorkspaceTab != t {
		u.captureTab(u.WorkspaceTab)
	}
	u.closeDialog()
	u.WorkspaceTab = t
	t.unread = false
	u.tabPages.SwitchToPage(t.saved.ID)
	u.refreshTitle()
	u.app.SetFocus(t.editor)
	u.queueWorkspaceSave()
}
func (u *Workbench) newTab() {
	if u.modal {
		return
	}
	u.newTabPicker = true
	u.showConnections()
}
func (u *Workbench) cycleTab(delta int) {
	if u.modal || len(u.tabs) < 2 {
		return
	}
	for i, tab := range u.tabs {
		if tab == u.WorkspaceTab {
			u.activateTab(u.tabs[(i+delta+len(u.tabs))%len(u.tabs)])
			return
		}
	}
}
func (u *Workbench) closeTab(t *WorkspaceTab) {
	if u.guardEdits(t, func() { u.closeTab(t) }) {
		return
	}
	if t.closed {
		return
	}
	t.closed = true
	t.cancel()
	index := 0
	for i, candidate := range u.tabs {
		if candidate == t {
			index = i
			u.tabs = append(u.tabs[:i], u.tabs[i+1:]...)
			break
		}
	}
	u.tabPages.RemovePage(t.saved.ID)
	if len(u.tabs) == 0 {
		u.createTab(SavedTab{})
	}
	if u.WorkspaceTab == t {
		u.WorkspaceTab = nil
		u.activateTab(u.tabs[min(index, len(u.tabs)-1)])
	}
	u.queueWorkspaceSave()
	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		t.workers.Wait()
		t.editor.Close()
		t.pager.Close()
		if t.db != nil {
			t.db.Close()
		}
	}()
}
func (u *Workbench) startTab(t *WorkspaceTab, width, height int) {
	if t.started || t.closed {
		return
	}
	t.started = true
	full := u.config.NvimConfig
	u.workers.Add(1)
	t.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer t.workers.Done()
		err := t.editor.Start(t.ctx, full, width, height)
		u.post(func() {
			if t.closed {
				return
			}
			if err != nil {
				t.showError("Neovim: " + err.Error())
			} else if u.workspaceErr != nil {
				t.showError(u.workspaceErr.Error() + "\nThe existing workspace file has been left unchanged.")
			} else if t.pendingTable != nil {
				u.applyPendingTableOpen(t)
			} else if t == u.WorkspaceTab && t.name == "" && !u.modal {
				u.showConnections()
			}
		})
	}()
}
func (u *Workbench) workspaceSnapshot() Workspace {
	state := Workspace{Version: 1}
	if u.WorkspaceTab != nil {
		state.Active = u.saved.ID
	}
	for _, t := range u.tabs {
		saved := t.saved
		saved.Connection = t.name
		saved.Buffer.Lines = append([]string(nil), saved.Buffer.Lines...)
		state.Tabs = append(state.Tabs, saved)
	}
	return state
}
func (u *Workbench) queueWorkspaceSave() {
	if u.workspaceErr != nil || u.workspace == nil {
		return
	}
	u.workspaceRevision++
	save := workspaceSave{u.workspaceSnapshot(), u.workspaceRevision}
	select {
	case u.saves <- save:
	default:
		select {
		case <-u.saves:
		default:
		}
		u.saves <- save
	}
}
func (u *Workbench) saveWorkspaceOnExit() error {
	if u.workspaceErr != nil {
		return u.workspaceErr
	}
	for _, t := range u.tabs {
		u.captureTab(t)
	}
	u.workspaceRevision++
	return u.workspace.Save(u.workspaceSnapshot(), u.workspaceRevision)
}
func (u *Workbench) saveLoop() {
	for {
		select {
		case <-u.ctx.Done():
			return
		case save := <-u.saves:
			if err := u.workspace.Save(save.state, save.revision); err != nil {
				u.post(func() {
					if u.WorkspaceTab != nil {
						u.status.SetText(" Workspace autosave failed: " + err.Error())
					}
				})
			}
		}
	}
}
