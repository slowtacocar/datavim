package tui

import (
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"

	appconfig "datavim/internal/config"
	"datavim/internal/testutil"
	"datavim/internal/workspace"
)

func TestTabCycleUsesSidebarOrder(t *testing.T) {
	c, err := appconfig.Load(filepath.Join(t.TempDir(), "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	u := New(testutil.Simulation(t, 100, 30), c)
	defer u.cancel()
	a := u.workspaceTab
	b := u.createTab(workspace.SavedTab{})
	cTab := u.createTab(workspace.SavedTab{})
	d := u.createTab(workspace.SavedTab{})
	u.activateTab(cTab)
	u.activateTab(a)
	u.activateTab(d)
	for _, tc := range []struct {
		delta int
		want  *workspaceTab
	}{{-1, cTab}, {-1, b}, {1, cTab}, {1, d}, {1, a}, {-1, d}} {
		u.cycleTab(tc.delta)
		if u.workspaceTab != tc.want {
			t.Fatal("tab cycle did not follow sidebar order")
		}
	}
	u.activateTab(b)
	u.closeTab(b)
	u.workers.Wait()
	if u.workspaceTab != cTab {
		t.Fatal("closing a tab did not select its neighbor")
	}
	u.cycleTab(-1)
	if u.workspaceTab != a {
		t.Fatal("closed tab remained in cycle")
	}
}
func TestBracketBindingsPreserveEscape(t *testing.T) {
	for _, tc := range []struct {
		event *tcell.EventKey
		want  int
	}{
		{tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModCtrl), -1},
		{tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModCtrl), 1},
		{tcell.NewEventKey(tcell.KeyCtrlLeftSq, 0, 0), -1},
		{tcell.NewEventKey(tcell.KeyCtrlRightSq, 0, 0), 1},
		{tcell.NewEventKey(tcell.KeyGS, 0, 0), 1},
		{tcell.NewEventKey(tcell.KeyEscape, 0, 0), 0},
		{tcell.NewEventKey(tcell.KeyRune, '[', 0), 0},
		{tcell.NewEventKey(tcell.KeyRune, ']', 0), 0},
	} {
		if got := tabCycleDirection(tc.event); got != tc.want {
			t.Fatalf("%s: got %d want %d", tc.event.Name(), got, tc.want)
		}
	}
}
