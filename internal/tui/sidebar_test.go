package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"

	appconfig "datavim/internal/config"
	"datavim/internal/testutil"
	"datavim/internal/workspace"
)

func TestSidebarRendersSQLPreviewAndConnection(t *testing.T) {
	screen := testutil.Simulation(t, 100, 24)
	config, err := appconfig.Load(filepath.Join(t.TempDir(), "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	u := New(screen, config)
	defer u.cancel()
	u.name = "Analytics"
	u.workspaceTab.setBuffer(workspace.BufferSnapshot{Lines: []string{"", "  SELECT customer_id,", "    total FROM orders", "WHERE status='active'"}})
	u.sidebar.SetRect(0, 0, 36, 22)
	u.sidebar.Draw(screen)
	var visible strings.Builder
	for y := 0; y < 22; y++ {
		visible.WriteString(lineText(screen, y, 36))
		visible.WriteByte('\n')
	}
	text := visible.String()
	for _, expected := range []string{"SELECT customer_id,", "total FROM orders", "Analytics", "New query"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("sidebar missing %q: %s", expected, text)
		}
	}
	if strings.Contains(text, "Query 1") {
		t.Fatal("generic query title was used instead of the buffer preview")
	}
	for _, width := range []int{1, 2, 3, 4, 8} {
		s := clipPreview("雪雪 café more text", width)
		if !utf8.ValidString(s) || uniseg.StringWidth(s) > width {
			t.Fatalf("bad Unicode clipping at width %d: %q", width, s)
		}
	}
}
func TestSidebarScrollAndSelectionVisibility(t *testing.T) {
	screen := testutil.Simulation(t, 100, 24)
	config, err := appconfig.Load(filepath.Join(t.TempDir(), "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	u := New(screen, config)
	defer u.cancel()
	for i := 0; i < 8; i++ {
		u.createTab(workspace.SavedTab{Connection: "Demo", Buffer: workspace.BufferSnapshot{Lines: []string{"SELECT 1"}}})
	}
	u.activateTab(u.tabs[len(u.tabs)-1])
	u.sidebar.SetRect(0, 0, 30, 14)
	u.sidebar.Draw(screen)
	before := u.sidebar.start
	if before == 0 {
		t.Fatal("selected query was not scrolled into view")
	}
	u.sidebar.MouseHandler()(tview.MouseScrollUp, tcell.NewEventMouse(10, 6, tcell.WheelUp, 0), func(tview.Primitive) {})
	u.sidebar.Draw(screen)
	if u.sidebar.start != before-1 {
		t.Fatal("manual scrolling was forced back to the selected query")
	}
	u.activateTab(u.tabs[0])
	u.sidebar.Draw(screen)
	if u.sidebar.start != 0 {
		t.Fatal("switching queries did not reveal the active query")
	}
}
func TestSidebarPreviewUpdatesWhileEditing(t *testing.T) {
	u, _, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	u.editor.Client().Input("iSELECT customer_id<CR>FROM customers<Esc>")
	waitUI(t, u, func() bool { return u.preview == [2]string{"SELECT customer_id", "FROM customers"} })
}
