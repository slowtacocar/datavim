package tui

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
	"datavim/internal/theme"
	"datavim/internal/updater"
	"datavim/internal/workspace"
)

type Workbench struct {
	connector      database.Connector
	appUpdate      *updater.AppUpdate
	catalogKeys    map[string]string
	catalogs       *database.CatalogCache
	tablePicker    *tablePicker
	relationPicker *relationPicker
	columnPicker   *columnPicker
	pendingEdit    *tableEditRequest
	catalogByName  map[string]database.CatalogSnapshot
	*workspaceTab
	app               *tview.Application
	screen            *clipboardScreen
	pages, tabPages   *tview.Pages
	title             *tview.TextView
	tabs              []*workspaceTab
	sidebar           *tabSidebar
	nextTab           int
	config            *appconfig.Config
	modal             bool
	dialogReturnFocus tview.Primitive
	newTabPicker      bool
	updates           chan func()
	redraws           chan struct{}
	ctx               context.Context
	cancel            context.CancelFunc
	workers           sync.WaitGroup
	workspace         *workspace.WorkspaceStore
	workspaceErr      error
	workspaceRevision uint64
	saves             chan workspaceSave
}

func New(screen tcell.Screen, c *appconfig.Config) *Workbench {
	ctx, cancel := context.WithCancel(context.Background())
	terminal := &clipboardScreen{Screen: screen}
	u := &Workbench{
		connector: database.Connect,
		app:       tview.NewApplication().SetScreen(terminal).EnableMouse(true).EnablePaste(true),
		screen:    terminal, config: c,
		updates: make(chan func(), 128), redraws: make(chan struct{}, 1),
		ctx: ctx, cancel: cancel, saves: make(chan workspaceSave, 1),
	}
	u.catalogs = defaultCatalogCache()
	u.catalogByName = map[string]database.CatalogSnapshot{}
	u.catalogKeys = map[string]string{}
	tview.Styles.PrimitiveBackgroundColor = theme.Background
	tview.Styles.ContrastBackgroundColor = tcell.NewHexColor(0x243147)
	tview.Styles.PrimaryTextColor = theme.Foreground
	tview.Styles.BorderColor = theme.BorderColor
	u.title = tview.NewTextView().SetTextColor(theme.Foreground)
	u.title.SetBackgroundColor(tcell.NewHexColor(0x243147))
	button := tview.NewButton("Tab connection").SetSelectedFunc(u.showConnections)
	toolbar := tview.NewFlex().AddItem(u.title, 0, 1, false).AddItem(button, 16, 0, false)
	u.tabPages = tview.NewPages()
	u.sidebar = newTabSidebar(u)
	footer := tview.NewTextView().SetWrap(false)
	footer.SetBackgroundColor(tcell.NewHexColor(0x243147))
	body := tview.NewFlex().AddItem(u.sidebar, 28, 0, false).AddItem(u.tabPages, 0, 1, true)
	lastHints := ""
	u.app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		screen.HideCursor()
		if u.workspaceTab == nil || !u.editor.HasFocus() {
			screen.SetCursorStyle(tcell.CursorStyleDefault)
		}
		width, _ := screen.Size()
		if hints := u.shortcutHints(width); hints != lastHints {
			footer.SetText(hints)
			lastHints = hints
		}
		sidebarWidth := min(36, max(24, width/4))
		if width < 64 {
			sidebarWidth = max(14, width/3)
		}
		body.ResizeItem(u.sidebar, sidebarWidth, 0)
		return false
	})
	layout := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(toolbar, 1, 0, false).AddItem(body, 0, 1, true).AddItem(footer, 1, 0, false)
	u.pages = tview.NewPages().AddPage("main", layout, true, true)
	var state workspace.Workspace
	u.workspace, state, u.workspaceErr = workspace.Load(filepath.Join(filepath.Dir(c.FilePath()), "workspace.json"))
	if u.workspaceErr == nil {
		seen := map[string]bool{}
		tableTabs := map[string]*workspaceTab{}
		for _, saved := range state.Tabs {
			if saved.ID != "" && seen[saved.ID] {
				continue
			}
			tableKey := ""
			if saved.Kind == "table" && saved.Table != nil {
				profile := c.Connections[saved.Connection]
				tableKey = tableTabIdentity(saved.Connection, *saved.Table, profile.Str("driver"))
				if existing := tableTabs[tableKey]; existing != nil {
					if state.Active == saved.ID {
						u.workspaceTab = existing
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
				u.workspaceTab = tab
			}
		}
	}
	if len(u.tabs) == 0 {
		u.createTab(workspace.SavedTab{})
	}
	if u.workspaceTab == nil {
		u.workspaceTab = u.tabs[0]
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
		tab := u.workspaceTab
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
