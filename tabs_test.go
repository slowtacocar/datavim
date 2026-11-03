package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func runWorkspaceUI(t *testing.T, c *Config) (*Workbench, tcell.SimulationScreen, func()) {
	t.Helper()
	screen := simulation(t, 140, 40)
	u := newWorkbench(screen, c)
	u.catalogs = newCatalogCache(t.TempDir())
	done := make(chan struct{})
	var runErr error
	go func() { runErr = u.Run(); close(done) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			u.app.Stop()
			select {
			case <-done:
				if runErr != nil {
					t.Errorf("workspace shutdown: %v", runErr)
				}
			case <-time.After(8 * time.Second):
				t.Error("workspace failed to shut down")
			}
		})
	}
	t.Cleanup(stop)
	waitUI(t, u, func() bool { return u.editor.Ready() })
	return u, screen, stop
}
func bufferLines(t *testing.T, tab *WorkspaceTab) []string {
	t.Helper()
	state, err := tab.editor.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return state.Lines
}
func TestTabsSeparateConnectionsResultsAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	c, err := loadConfig(path, false)
	if err != nil {
		t.Fatal(err)
	}
	c.Connections["Demo A"] = Profile{"driver": "demo"}
	c.Connections["Demo B"] = Profile{"driver": "demo"}
	c.save()
	u, screen, stop := runWorkspaceUI(t, c)
	waitUI(t, u, func() bool { return u.modal })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.name == "Demo A" && !u.busy })
	first := u.WorkspaceTab
	first.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 11 AS first")})
	first.editor.Client().SetBufferName(0, filepath.Join(t.TempDir(), "first.sql"))
	first.editor.Client().SetWindowCursor(0, [2]int{1, 4})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return first.table.result != nil && !first.busy })
	firstResult := first.table.result
	screen.InjectKey(tcell.KeyCtrlT, 0, 0)
	waitUI(t, u, func() bool { return u.modal && u.newTabPicker })
	if len(u.tabs) != 1 || u.WorkspaceTab != first {
		t.Fatal("new tab was created before choosing a connection")
	}
	screen.InjectKey(tcell.KeyDown, 0, 0)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool {
		return len(u.tabs) == 2 && u.WorkspaceTab != first && u.editor.Ready() && !u.busy && !u.modal
	})
	second := u.WorkspaceTab
	if second.table.result != nil || second.name != "Demo B" || second.db == nil {
		t.Fatal("new tab did not use its explicitly selected connection")
	}
	if got := bufferLines(t, second); len(got) != 1 || got[0] != "" {
		t.Fatal("new tab inherited SQL instead of starting empty")
	}
	second.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 22 AS second;")})
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModCtrl)
	waitUI(t, u, func() bool { return second.table.result != nil && !second.busy })
	if first.db == second.db || first.name != "Demo A" || first.table.result != firstResult {
		t.Fatal("second tab changed the first tab's connection or results")
	}
	// Finish a query after switching away; the result must land in its owning tab.
	u.post(func() { u.executeTabQuery(second, "SELECT 23 AS background;"); u.activateTab(first) })
	waitUI(t, u, func() bool {
		return !second.busy && second.table.result.Rows[0][0].Text == "23" && u.WorkspaceTab == first
	})
	if first.table.result != firstResult || !second.unread {
		t.Fatal("background result was delivered to the wrong tab")
	}
	if got := bufferLines(t, first); got[0] != "SELECT 11 AS first" {
		t.Fatal("first SQL buffer changed")
	}
	if got := bufferLines(t, second); got[0] != "SELECT 22 AS second;" {
		t.Fatal("second SQL buffer changed")
	}
	// TextChanged autosave should persist without switching tabs or quitting.
	first.editor.Client().Input("A -- persisted<Esc>")
	statePath := filepath.Join(filepath.Dir(path), "workspace.json")
	waitUI(t, u, func() bool {
		_, state, err := loadWorkspace(statePath)
		return err == nil && len(state.Tabs) == 2 && len(state.Tabs[0].Buffer.Lines) > 0 && state.Tabs[0].Buffer.Lines[0] == "SELECT 11 AS first -- persisted"
	})
	stop()
	info, err := os.Stat(statePath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("SQL workspace was not saved privately")
	}
	c, err = loadConfig(path, false)
	if err != nil {
		t.Fatal(err)
	}
	restored, keys, stopRestored := runWorkspaceUI(t, c)
	if len(restored.tabs) != 2 || restored.saved.ID != first.saved.ID || restored.name != "Demo A" || restored.db != nil || restored.table.result != nil {
		t.Fatal("active tab, connection selection or empty restored results are incorrect")
	}
	if got := bufferLines(t, restored.WorkspaceTab); got[0] != "SELECT 11 AS first -- persisted" {
		t.Fatal("first buffer was not restored")
	}
	if restored.editor.initial.Filename != first.saved.Buffer.Filename {
		t.Fatal("buffer filename was not restored")
	}
	keys.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, restored, func() bool { return !restored.busy && restored.table.result != nil })
	if len(restored.table.result.Rows) != 1 || restored.table.result.Rows[0][0].Text != "11" {
		t.Fatal("restored tab did not lazily connect and run")
	}
	keys.InjectKey(tcell.KeyRune, '[', tcell.ModCtrl)
	waitUI(t, restored, func() bool { return restored.saved.ID == second.saved.ID && restored.editor.Ready() })
	if restored.name != "Demo B" || restored.db != nil || restored.table.result != nil {
		t.Fatal("second restored tab's connection/results were mixed")
	}
	if got := bufferLines(t, restored.WorkspaceTab); got[0] != "SELECT 22 AS second;" {
		t.Fatal("second buffer was not restored")
	}
	keys.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, restored, func() bool { return !restored.busy && restored.table.result != nil })
	if restored.table.result.Rows[0][0].Text != "22" {
		t.Fatal("second restored tab ran the wrong SQL")
	}
	keys.InjectKey(tcell.KeyF8, 0, 0)
	waitUI(t, restored, func() bool { return len(restored.tabs) == 1 && restored.saved.ID == first.saved.ID })
	stopRestored()
	_, state, err := loadWorkspace(statePath)
	if err != nil || len(state.Tabs) != 1 || state.Tabs[0].ID != first.saved.ID {
		t.Fatal("closed tab survived workspace save")
	}
}
func TestClosingFinalTabCreatesEmptyReplacement(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	old := u.WorkspaceTab
	screen.InjectKey(tcell.KeyF8, 0, 0)
	waitUI(t, u, func() bool { return len(u.tabs) == 1 && u.WorkspaceTab != old && u.editor.Ready() })
	if !old.closed || u.table.result != nil || u.db != nil {
		t.Fatal("final tab was not replaced cleanly")
	}
	if got := bufferLines(t, u.WorkspaceTab); len(got) != 1 || got[0] != "" {
		t.Fatal("replacement tab was not empty")
	}
}

func clickAt(screen tcell.SimulationScreen, x, y int) {
	screen.PostEventWait(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	screen.PostEventWait(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
}
func TestSidebarMouseNewSwitchAndClose(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && u.db != nil && !u.modal })
	first := u.WorkspaceTab
	u.post(func() { clickAt(screen, u.sidebar.newX+2, u.sidebar.newY) })
	waitUI(t, u, func() bool { return u.modal && u.newTabPicker })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return len(u.tabs) == 2 && u.WorkspaceTab != first && u.editor.Ready() })
	second := u.WorkspaceTab
	u.post(func() {
		for _, hit := range u.sidebar.hits {
			if hit.tab == first && !hit.close {
				clickAt(screen, hit.x+1, hit.y)
				return
			}
		}
	})
	waitUI(t, u, func() bool { return u.WorkspaceTab == first })
	u.post(func() {
		for _, hit := range u.sidebar.hits {
			if hit.tab == second && hit.close {
				clickAt(screen, hit.x+1, hit.y)
				return
			}
		}
	})
	waitUI(t, u, func() bool { return len(u.tabs) == 1 && second.closed && u.WorkspaceTab == first })
}
func TestClosingBusyTabCancelsOnlyItsQuery(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && u.db != nil && !u.modal })
	first := u.WorkspaceTab
	first.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<1000000000) SELECT sum(x) FROM n;")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return first.busy })
	screen.InjectKey(tcell.KeyCtrlT, 0, 0)
	waitUI(t, u, func() bool { return u.modal && u.newTabPicker })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return len(u.tabs) == 2 && u.WorkspaceTab != first && u.editor.Ready() && !u.busy })
	u.post(func() { u.closeTab(first) })
	waitUI(t, u, func() bool { return first.closed && len(u.tabs) == 1 })
	finished := make(chan struct{})
	go func() { first.workers.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(4 * time.Second):
		t.Fatal("closing the tab did not cancel its query")
	}
	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 99;")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return !u.busy && u.table.result != nil })
	if u.table.result.Rows[0][0].Text != "99" {
		t.Fatal("remaining tab stopped working")
	}
}

func TestTypedSQLKeepsTerminator(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	for _, r := range "iSELECT 41 AS tab_one;" {
		screen.InjectKey(tcell.KeyRune, r, 0)
	}
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		lines := bufferLines(t, u.WorkspaceTab)
		if len(lines) == 1 && lines[0] == "SELECT 41 AS tab_one;" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("typed SQL was changed: %q", bufferLines(t, u.WorkspaceTab))
}

func TestNewTabPickerCancellationAndNoGlobalConnection(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() { u.config.Default = "legacy default must not change" })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && !u.busy && u.db != nil })
	first := u.WorkspaceTab
	if u.config.Default != "legacy default must not change" {
		t.Fatal("tab connection updated a global default")
	}
	screen.InjectKey(tcell.KeyCtrlT, 0, 0)
	waitUI(t, u, func() bool { return u.modal && u.newTabPicker })
	if len(u.tabs) != 1 || u.WorkspaceTab != first {
		t.Fatal("opening the picker created an unconfigured tab")
	}
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && !u.newTabPicker })
	if len(u.tabs) != 1 || u.WorkspaceTab != first || first.name != "Demo" {
		t.Fatal("cancelling changed the existing tab")
	}
}
