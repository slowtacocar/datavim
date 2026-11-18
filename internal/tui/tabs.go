package tui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
	"datavim/internal/editor"
	"datavim/internal/workspace"
)

type workspaceTab struct {
	edits                         map[int]*bufferedRow
	editOrder, editRefs           []int
	nextInsert                    int
	applyEdits, discardEdits      *tview.Button
	saved                         workspace.SavedTab
	preview                       [2]string
	editor                        *editor.Editor
	table                         *virtualTable
	results                       *tview.Pages
	errors, status                *tview.TextView
	authText                      *tview.TextView
	auth                          database.AuthProgress
	authPreviousPage              string
	layout                        *tview.Flex
	pager                         *database.QueryPager
	resultQuery                   string
	resultNotice                  string
	page                          database.PageView
	pageInfo                      *tview.TextView
	previousPage, nextPage        *tview.Button
	pendingTable                  *tableOpenRequest
	db                            *database.Database
	name                          string
	busy, started, closed, unread bool
	queryCancel                   context.CancelFunc
	ctx                           context.Context
	cancel                        context.CancelFunc
	workers                       sync.WaitGroup
}

func (t *workspaceTab) showError(message string) {
	t.errors.SetText(message).ScrollToBeginning()
	t.results.SwitchToPage("error")
	t.status.SetText(" Error · F2 Connections · edit the query and run again")
}
func (t *workspaceTab) label() string {
	if t.isTable() {
		return t.saved.Table.Label("")
	}
	if t.saved.Buffer.Filename != "" {
		return filepath.Base(t.saved.Buffer.Filename)
	}
	return t.saved.Title
}
func (u *Workbench) createTab(saved workspace.SavedTab) *workspaceTab {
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
	t := &workspaceTab{saved: saved, editor: editor.New(), table: newTable(), name: saved.Connection, ctx: ctx, cancel: cancel}
	if t.isTable() {
		t.editor.SetTitle(" Query suffix ")
		t.table.SetTitle(" Results · Shift+Enter related rows ")
	}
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
	t.editor.Configure(editor.Options{Initial: saved.Buffer,
		OnRedraw: func() {
			select {
			case u.redraws <- struct{}{}:
			default:
			}
		},
		OnChange: func(buffer workspace.BufferSnapshot) {
			u.post(func() {
				if !t.closed && buffer.Revision >= t.saved.Buffer.Revision {
					t.setBuffer(buffer)
					u.queueWorkspaceSave()
				}
			})
		},
		OnResults: func() {
			u.post(func() {
				if !u.modal && u.workspaceTab == t {
					u.app.SetFocus(t.results)
				}
			})
		},
		OnClipboard:     func(text string) { u.screen.SetClipboard([]byte(text)) },
		OnClipboardRead: func() (string, bool) { return u.screen.readClipboard(t.ctx) },
		OnExit: func() {
			u.post(func() {
				if !t.closed {
					u.closeTab(t)
				}
			})
		},
	})
	t.table.onPaste = func(text string) { u.requestTableEdit("update", &text) }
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
	if u.workspaceTab == nil {
		return
	}
	u.title.SetText(" datavim / " + u.workspaceTab.label())
}
func (u *Workbench) captureTab(t *workspaceTab) {
	if t.editor.Ready() {
		if snapshot, err := t.editor.Snapshot(); err == nil {
			t.setBuffer(snapshot)
		}
	}
}
func (u *Workbench) activateTab(t *workspaceTab) {
	if t == nil || t.closed {
		return
	}
	if u.workspaceTab != nil && u.workspaceTab != t {
		u.captureTab(u.workspaceTab)
	}
	u.closeDialog()
	u.workspaceTab = t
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
		if tab == u.workspaceTab {
			u.activateTab(u.tabs[(i+delta+len(u.tabs))%len(u.tabs)])
			return
		}
	}
}
func (u *Workbench) closeTab(t *workspaceTab) {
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
		u.createTab(workspace.SavedTab{})
	}
	if u.workspaceTab == t {
		u.workspaceTab = nil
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
func (u *Workbench) startTab(t *workspaceTab, width, height int) {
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
			} else if t == u.workspaceTab && t.name == "" && !u.modal {
				u.showConnections()
			}
		})
	}()
}
