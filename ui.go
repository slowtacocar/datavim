package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type Workbench struct {
	appUpdate      *AppUpdate
	catalogKeys    map[string]string
	catalogs       *CatalogCache
	tablePicker    *TablePicker
	relationPicker *RelationPicker
	columnPicker   *ColumnPicker
	pendingEdit    *TableEditRequest
	catalogByName  map[string]CatalogSnapshot
	*WorkspaceTab
	app               *tview.Application
	screen            tcell.Screen
	pages, tabPages   *tview.Pages
	title             *tview.TextView
	tabs              []*WorkspaceTab
	sidebar           *TabSidebar
	nextTab           int
	config            *Config
	modal             bool
	newTabPicker      bool
	updates           chan func()
	redraws           chan struct{}
	ctx               context.Context
	cancel            context.CancelFunc
	workers           sync.WaitGroup
	workspace         *WorkspaceStore
	workspaceErr      error
	workspaceRevision uint64
	saves             chan workspaceSave
}

func newWorkbench(screen tcell.Screen, c *Config) *Workbench {
	ctx, cancel := context.WithCancel(context.Background())
	u := &Workbench{app: tview.NewApplication().SetScreen(screen).EnableMouse(true).EnablePaste(true), screen: screen, config: c, updates: make(chan func(), 128), redraws: make(chan struct{}, 1), ctx: ctx, cancel: cancel, saves: make(chan workspaceSave, 1)}
	u.catalogs = defaultCatalogCache()
	u.catalogByName = map[string]CatalogSnapshot{}
	u.catalogKeys = map[string]string{}
	tview.Styles.PrimitiveBackgroundColor = background
	tview.Styles.ContrastBackgroundColor = tcell.NewHexColor(0x243147)
	tview.Styles.PrimaryTextColor = foreground
	tview.Styles.BorderColor = borderColor
	u.title = tview.NewTextView().SetTextColor(foreground)
	u.title.SetBackgroundColor(tcell.NewHexColor(0x243147))
	button := tview.NewButton("Tab connection").SetSelectedFunc(u.showConnections)
	toolbar := tview.NewFlex().AddItem(u.title, 0, 1, false).AddItem(button, 16, 0, false)
	u.tabPages = tview.NewPages()
	u.sidebar = newTabSidebar(u)
	footer := tview.NewTextView().SetText(" ^Enter/F5 Run │ ^Space Tables │ F2 Connect │ ^T New │ ^[ / ^] Tabs │ F8 Close │ F4 Cancel │ ^Q Quit")
	footer.SetBackgroundColor(tcell.NewHexColor(0x243147))
	body := tview.NewFlex().AddItem(u.sidebar, 28, 0, false).AddItem(u.tabPages, 0, 1, true)
	u.app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		screen.HideCursor()
		if u.WorkspaceTab == nil || !u.editor.HasFocus() {
			screen.SetCursorStyle(tcell.CursorStyleDefault)
		}
		width, _ := screen.Size()
		sidebarWidth := min(36, max(24, width/4))
		if width < 64 {
			sidebarWidth = max(14, width/3)
		}
		body.ResizeItem(u.sidebar, sidebarWidth, 0)
		return false
	})
	layout := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(toolbar, 1, 0, false).AddItem(body, 0, 1, true).AddItem(footer, 1, 0, false)
	u.pages = tview.NewPages().AddPage("main", layout, true, true)
	var state Workspace
	u.workspace, state, u.workspaceErr = loadWorkspace(filepath.Join(filepath.Dir(c.path), "workspace.json"))
	if u.workspaceErr == nil {
		seen := map[string]bool{}
		tableTabs := map[string]*WorkspaceTab{}
		for _, saved := range state.Tabs {
			if saved.ID != "" && seen[saved.ID] {
				continue
			}
			tableKey := ""
			if saved.Kind == "table" && saved.Table != nil {
				profile := c.Connections[saved.Connection]
				tableKey = tableTabIdentity(saved.Connection, *saved.Table, profile.str("driver"))
				if existing := tableTabs[tableKey]; existing != nil {
					if state.Active == saved.ID {
						u.WorkspaceTab = existing
					}
					continue
				}
			}
			tab := u.createTab(saved)
			if tableKey != "" {
				tableTabs[tableKey] = tab
			}
			seen[tab.saved.ID] = true
			if tab.saved.ID == state.Active {
				u.WorkspaceTab = tab
			}
		}
	}
	if len(u.tabs) == 0 {
		u.createTab(SavedTab{})
	}
	if u.WorkspaceTab == nil {
		u.WorkspaceTab = u.tabs[0]
	}
	u.tabPages.SwitchToPage(u.saved.ID)
	u.refreshTitle()
	u.app.SetRoot(&frameMouseRoot{Primitive: u.pages, redraw: u.requestRedraw}, true).SetFocus(u.editor).SetInputCapture(u.key)
	return u
}
func (u *Workbench) requestRedraw() {
	select {
	case u.redraws <- struct{}{}:
	default:
	}
}
func (u *Workbench) post(fn func()) {
	select {
	case u.updates <- fn:
	case <-u.ctx.Done():
	}
}
func (u *Workbench) dispatch() {
	ticker := time.NewTicker(time.Second / 60)
	defer ticker.Stop()
	dirty := false
	for {
		select {
		case <-u.ctx.Done():
			return
		case fn := <-u.updates:
			u.app.QueueUpdateDraw(func() { fn(); u.showAppUpdate() })
		case <-u.redraws:
			dirty = true
		case <-ticker.C:
			if dirty {
				dirty = false
				u.app.QueueUpdateDraw(func() {})
			}
		}
	}
}
func (u *Workbench) Run() error {
	go u.dispatch()
	go u.saveLoop()
	go u.catalogLoop()
	mouseEnabled := false
	u.app.SetAfterDrawFunc(func(tcell.Screen) {
		if !mouseEnabled {
			u.screen.EnableMouse(tcell.MouseButtonEvents | tcell.MouseDragEvents)
			mouseEnabled = true
		}
		tab := u.WorkspaceTab
		if !tab.started {
			_, _, width, height := tab.editor.GetInnerRect()
			u.startTab(tab, width, height)
		}
	})
	err := u.app.Run()
	saveErr := u.saveWorkspaceOnExit()
	u.cancel()
	for _, tab := range u.tabs {
		tab.cancel()
	}
	u.workers.Wait()
	for _, tab := range u.tabs {
		tab.editor.Close()
		tab.pager.Close()
		if tab.db != nil {
			tab.db.Close()
		}
	}
	if err != nil {
		return err
	}
	return saveErr
}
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
			u.closeTab(u.WorkspaceTab)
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
			u.stopResults(u.WorkspaceTab)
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
		u.copyAuthURL(u.WorkspaceTab)
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyF6 {
		u.applyTableEdits(u.WorkspaceTab)
		return nil
	}
	if !u.modal && event.Key() == tcell.KeyF7 {
		u.confirmDiscard(u.WorkspaceTab)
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
func (u *Workbench) showError(message string) { u.WorkspaceTab.showError(message) }
func (u *Workbench) connect(name string)      { u.connectTab(u.WorkspaceTab, name, "") }
func (u *Workbench) connectTab(tab *WorkspaceTab, name, pendingQuery string) {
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
	if tab == u.WorkspaceTab {
		u.closeDialog()
	}
	tab.busy = true
	tab.status.SetText(" Connecting to " + name + "… complete browser sign-in if prompted")
	limit := u.config.RowLimit
	ctx, cancel := context.WithTimeout(tab.ctx, 10*time.Minute)
	ctx = u.authContext(ctx, tab)
	tab.auth = AuthProgress{}
	tab.queryCancel = cancel
	u.workers.Add(1)
	tab.workers.Add(1)
	go func() {
		defer u.workers.Done()
		defer tab.workers.Done()
		candidate, err := connectDatabase(ctx, profile, limit)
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
			tab.page = PageView{}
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
			if tab == u.WorkspaceTab {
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
func (u *Workbench) disposeDatabase(db *Database) {
	u.workers.Add(1)
	go func() { defer u.workers.Done(); db.Close() }()
}
func (u *Workbench) runQuery() {
	tab := u.WorkspaceTab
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
		query, err = tableQuery(*tab.saved.Table, profile.str("driver"), query)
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
func (u *Workbench) executeTabQuery(tab *WorkspaceTab, query string) {
	if u.guardEdits(tab, func() { u.executeTabQuery(tab, query) }) {
		return
	}
	tab.busy = true
	tab.status.SetText(" Running query… · F4 cancels this tab")
	ctx, cancel := context.WithCancel(tab.ctx)
	ctx = u.authContext(ctx, tab)
	tab.auth = AuthProgress{}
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
			pager.cleanupWith(tab.ctx, cancel)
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
			tab.unread = tab != u.WorkspaceTab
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
			if tab.focusResults && tab == u.WorkspaceTab && !u.modal {
				u.app.SetFocus(tab.table)
				tab.focusResults = false
			}
		})
	}()
}
func (u *Workbench) disposePager(p *QueryPager) {
	if p == nil {
		return
	}
	u.workers.Add(1)
	go func() { defer u.workers.Done(); p.Close() }()
}
func (u *Workbench) updatePagerBar(tab *WorkspaceTab) {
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
func (u *Workbench) showPage(tab *WorkspaceTab, v PageView) {
	tab.page = v
	// Preserve the horizontal position when paging through wide results.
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
func (u *Workbench) movePage(tab *WorkspaceTab, delta int) {
	if tab.closed || tab.busy || tab.pager == nil || delta > 0 && !tab.page.Next || delta < 0 && !tab.page.Previous {
		return
	}
	tab.busy = true
	pager := tab.pager
	tab.queryCancel = pager.stream.cancel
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
			tab.unread = tab != u.WorkspaceTab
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
func (u *Workbench) stopResults(tab *WorkspaceTab) {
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
func center(p tview.Primitive, w, h int) tview.Primitive {
	return tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nil, 0, 1, false).AddItem(p, h, 1, true).AddItem(nil, 0, 1, false), w, 1, true).AddItem(nil, 0, 1, false)
}
func (u *Workbench) dialog(p tview.Primitive, w, h int) {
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
	if u.WorkspaceTab != nil {
		if column != nil {
			u.app.SetFocus(u.table)
		} else {
			u.app.SetFocus(u.editor)
		}
	}
	if u.appUpdate != nil {
		u.post(func() { u.showAppUpdate() })
	}
}
func (u *Workbench) showConnections() {
	if u.busy && !u.newTabPicker {
		u.operationInProgress(u.WorkspaceTab)
		return
	}
	openingTab := u.newTabPicker
	choose := func(name string) {
		if openingTab {
			u.closeDialog()
			tab := u.createTab(SavedTab{Connection: name})
			u.activateTab(tab)
			u.connectTab(tab, name, "")
		} else {
			u.connect(name)
		}
	}
	list := tview.NewList().ShowSecondaryText(true)
	names := u.config.names()
	for _, name := range names {
		name := name
		list.AddItem(name, profileDetail(u.config.Connections[name]), 0, func() { choose(name) })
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
	content.SetBorder(true).SetTitle(" Connections · Enter to connect · Tab for actions ").SetBorderColor(focusColor)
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
func (u *Workbench) settings() {
	limit := strconv.Itoa(u.config.PageSize)
	full := u.config.NvimConfig
	form := tview.NewForm().AddInputField("Rows per page", limit, 10, tview.InputFieldInteger, func(s string) { limit = s }).AddCheckbox("Full personal Neovim config", full, func(v bool) { full = v })
	form.AddButton("Save", func() {
		n, err := strconv.Atoi(limit)
		if err != nil || n < 1 {
			form.SetTitle(" Settings · page size must be positive ")
			return
		}
		u.config.PageSize = n
		u.config.NvimConfig = full
		if err = u.config.save(); err != nil {
			form.SetTitle(" Save failed: " + err.Error())
			return
		}
		u.showConnections()
	}).AddButton("Cancel", u.showConnections)
	form.SetBorder(true).SetTitle(" Settings · page size applies next query · config next launch ")
	u.dialog(form, 75, 12)
}
func (u *Workbench) connectionForm(original string) {
	values := Profile{"driver": "postgresql", "auth": "iam", "port": "5432", "region": "us-east-1"}
	if original != "" {
		for k, v := range u.config.Connections[original] {
			values[k] = v
		}
	}
	name := original
	readonly := strings.Contains(values.str("options"), "default_transaction_read_only=on")
	var build func()
	build = func() {
		form := tview.NewForm()
		form.AddInputField("Name", name, 42, nil, func(s string) { name = s })
		drivers := []string{"PostgreSQL", "Snowflake"}
		driver := values.str("driver")
		idx := 0
		if driver == "snowflake" {
			idx = 1
		}
		form.AddDropDown("Engine", drivers, idx, func(_ string, index int) {
			next := []string{"postgresql", "snowflake"}[index]
			if next != values.str("driver") {
				values["driver"] = next
				build()
			}
		})
		add := func(label, key string) {
			form.AddInputField(label, values.str(key), 42, nil, func(s string) { values[key] = s })
		}
		switch driver {
		case "postgresql", "postgres":
			authIndex := 0
			if values.str("auth") != "iam" {
				authIndex = 1
			}
			form.AddDropDown("Authentication", []string{"AWS IAM / SSO", "libpq / .pgpass"}, authIndex, func(_ string, index int) {
				next := []string{"iam", "password"}[index]
				if next != values.str("auth") {
					values["auth"] = next
					build()
				}
			})
			add("Host", "host")
			add("Port", "port")
			add("Database", "dbname")
			add("Database user", "user")
			if values.str("auth") == "iam" {
				add("AWS profile", "aws_profile")
				add("AWS region", "region")
			}
			form.AddCheckbox("Read-only session", readonly, func(v bool) { readonly = v })
		case "snowflake":
			add("Saved Snowflake profile", "connection_name")
			add("Connections file (optional)", "connections_file_path")
		}
		form.AddInputField("Enabled schemas (blank = all)", strings.Join(values.schemas(), ", "), 42, nil, func(s string) { values["enabled_schemas"] = s })
		form.AddButton("Save", func() {
			name = strings.TrimSpace(name)
			fail := func(message string) { form.SetTitle(" " + message + " ") }
			if name == "" {
				fail("Enter a name")
				return
			}
			if _, exists := u.config.Connections[name]; exists && name != original {
				fail("That name already exists")
				return
			}
			p := Profile{}
			allowed := []string{}
			switch values.str("driver") {
			case "postgres", "postgresql":
				allowed = []string{"driver", "auth", "host", "port", "dbname", "user", "aws_profile", "region", "password", "dsn", "sslmode", "options"}
				port, err := strconv.Atoi(values.str("port"))
				if err != nil || port < 1 || port > 65535 {
					fail("Invalid port")
					return
				}
				if values.str("auth") == "iam" {
					for _, key := range []string{"host", "dbname", "user", "aws_profile", "region"} {
						if values.str(key) == "" {
							fail("IAM requires " + key)
							return
						}
					}
				}
			case "snowflake":
				allowed = []string{"driver", "connection_name", "connections_file_path"}
				if values.str("connection_name") == "" {
					fail("Enter a saved Snowflake profile")
					return
				}
			}
			for _, key := range allowed {
				if v, ok := values[key]; ok && fmt.Sprint(v) != "" {
					p[key] = v
				}
			}
			if schemas := values.schemas(); len(schemas) > 0 {
				p["enabled_schemas"] = schemas
			}
			if p.str("driver") == "postgresql" {
				opts := strings.ReplaceAll(p.str("options"), "-c default_transaction_read_only=on", "")
				if readonly {
					opts += " -c default_transaction_read_only=on"
				}
				p["options"] = strings.TrimSpace(opts)
			}
			old := u.config.Connections[original]
			oldDefault := u.config.Default
			u.config.Connections[name] = p
			if original != "" && original != name {
				delete(u.config.Connections, original)
				if u.config.Default == original {
					u.config.Default = name
				}
			}
			if err := u.config.save(); err != nil {
				u.config.Default = oldDefault
				delete(u.config.Connections, name)
				if original != "" {
					u.config.Connections[original] = old
				}
				fail("Cannot save: " + err.Error())
				return
			}
			if original != "" && original != name {
				for _, tab := range u.tabs {
					if tab.name == original {
						tab.name = name
						tab.saved.Connection = name
					}
				}
				u.refreshTitle()
				u.queueWorkspaceSave()
			}
			u.showConnections()
		}).AddButton("Cancel", u.showConnections)
		form.SetBorder(true).SetTitle(" Connection · Tab moves between fields ")
		u.dialog(form, 85, 28)
	}
	build()
}
