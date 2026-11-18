package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
	"datavim/internal/testutil"
)

func waitUI(t *testing.T, u *Workbench, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		answer := make(chan bool, 1)
		u.post(func() { answer <- condition() })
		select {
		case ok := <-answer:
			if ok {
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("UI event loop stalled")
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("UI condition timed out")
}
func startTestUI(t *testing.T) (*Workbench, tcell.SimulationScreen, chan error) {
	t.Helper()
	screen := testutil.Simulation(t, 120, 40)
	c, err := appconfig.Load(filepath.Join(t.TempDir(), "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	c.Connections["Demo"] = appconfig.Profile{"driver": "demo"}
	u := New(screen, c)
	u.connector = testConnectDatabase
	u.catalogs = database.NewCatalogCache(t.TempDir(), testIntrospectCatalog)
	done := make(chan error, 1)
	go func() { done <- u.Run() }()
	waitUI(t, u, func() bool { return u.modal && u.editor.Ready() })
	t.Cleanup(func() {
		u.app.Stop()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("UI did not shut down")
		}
	})
	return u, screen, done
}
func TestUIQuerySwitchErrorRecoveryAndInput(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.name == "Demo" && !u.busy && !u.modal })
	if err := u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT * FROM demo;")}); err != nil {
		t.Fatal(err)
	}
	u.editor.Client().Input("i")
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModCtrl)
	waitUI(t, u, func() bool { return u.table.result != nil && !u.busy })
	if len(u.table.result.Rows) != 200 {
		t.Fatalf("rows: %d", len(u.table.result.Rows))
	}
	var mode string
	if err := u.editor.Client().ExecLua("return vim.api.nvim_get_mode().mode", &mode); err != nil || mode != "i" {
		t.Fatalf("query shortcut changed insert mode: %q %v", mode, err)
	}
	u.editor.Client().Input("<Esc>")
	screen.InjectKey(tcell.KeyCtrlJ, 0, 0)
	waitUI(t, u, func() bool { return u.table.HasFocus() })
	u.post(func() {
		x, y, _, _ := u.table.GetInnerRect()
		screen.PostEventWait(tcell.NewEventMouse(x+10, y+3, tcell.WheelDown, 0))
	})
	waitUI(t, u, func() bool { return u.table.top > 0 })
	screen.InjectKey(tcell.KeyCtrlK, 0, 0)
	waitUI(t, u, func() bool { return u.editor.HasFocus() })
	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT missing;")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { name, _ := u.results.GetFrontPage(); return !u.busy && name == "error" })
	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 42 AS answer;")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool {
		name, _ := u.results.GetFrontPage()
		return !u.busy && name == "table" && len(u.table.result.Rows) == 1
	})
	if u.table.result.Rows[0][0].Text != "42" {
		t.Fatal("recovery returned wrong value")
	}
	screen.InjectKey(tcell.KeyF2, 0, 0)
	waitUI(t, u, func() bool { return u.modal })
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && u.editor.HasFocus() })

	u.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("")})
	screen.InjectKey(tcell.KeyRune, 'i', 0)
	screen.InjectKey(tcell.KeyCtrlK, 0, tcell.ModCtrl)
	screen.InjectKey(tcell.KeyRune, 'a', 0)
	screen.InjectKey(tcell.KeyRune, 'e', 0)
	screen.InjectKey(tcell.KeyEscape, 0, 0)

	// Buffer RPCs can wait for a pending digraph. Keep them off the UI goroutine
	// so it can deliver the rest of the injected keys, including Escape.
	type bufferReply struct {
		lines [][]byte
		err   error
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		reply := make(chan bufferReply, 1)
		go func() { lines, err := u.editor.Client().BufferLines(0, 0, -1, true); reply <- bufferReply{lines, err} }()
		select {
		case result := <-reply:
			if result.err == nil && len(result.lines) > 0 && string(result.lines[0]) == "æ" {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("digraph: %q %v", result.lines, result.err)
			}
		case <-time.After(time.Until(deadline)):
			t.Fatal("digraph input did not complete")
		}
		time.Sleep(10 * time.Millisecond)
	}

}
func TestConnectionFailurePreservesSession(t *testing.T) {
	u, _, _ := startTestUI(t)
	u.post(func() { u.connect("Demo") })
	waitUI(t, u, func() bool { return u.db != nil && !u.busy })
	old := u.db
	u.post(func() { u.config.Connections["Broken"] = appconfig.Profile{"driver": "invalid"}; u.connect("Broken") })
	waitUI(t, u, func() bool { name, _ := u.results.GetFrontPage(); return !u.busy && name == "error" })
	if u.db != old || u.name != "Demo" {
		t.Fatal("failed connection replaced active session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := old.Execute(ctx, "SELECT 1")
	if err != nil || !strings.Contains(r.Rows[0][0].Text, "1") {
		t.Fatal("old session no longer usable")
	}
}

func findForm(primitive tview.Primitive) *tview.Form {
	if form, ok := primitive.(*tview.Form); ok {
		return form
	}
	if flex, ok := primitive.(*tview.Flex); ok {
		for i := 0; i < flex.GetItemCount(); i++ {
			if form := findForm(flex.GetItem(i)); form != nil {
				return form
			}
		}
	}
	return nil
}
func TestUIConnectionFormAndSettings(t *testing.T) {
	u, _, _ := startTestUI(t)
	var validation string
	done := make(chan struct{})
	u.post(func() {
		defer close(done)
		u.connectionForm("")
		_, dialog := u.pages.GetFrontPage()
		form := findForm(dialog)
		if form == nil {
			validation = "connection form missing"
			return
		}
		for label, value := range map[string]string{"Name": "IAM test", "Host": "db.example.com", "Database": "autopilot", "Database user": "me@example.com", "AWS profile": "root_db"} {
			form.GetFormItemByLabel(label).(*tview.InputField).SetText(value)
		}
		form.GetFormItemByLabel("Read-only session").(*tview.Checkbox).SetChecked(true)
		form.GetButton(0).InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), func(p tview.Primitive) { u.app.SetFocus(p) })
		p, ok := u.config.Connections["IAM test"]
		if !ok || p.Str("auth") != "iam" || !strings.Contains(p.Str("options"), "default_transaction_read_only=on") {
			validation = "IAM form did not save correctly"
			return
		}
		u.connectionForm("IAM test")
		_, dialog = u.pages.GetFrontPage()
		form = findForm(dialog)
		form.GetFormItemByLabel("Engine").(*tview.DropDown).SetCurrentOption(1)
		_, dialog = u.pages.GetFrontPage()
		form = findForm(dialog)
		form.GetFormItemByLabel("Saved Snowflake profile").(*tview.InputField).SetText("default")
		form.GetFormItemByLabel("Name").(*tview.InputField).SetText("Warehouse")
		form.GetFormItemByLabel("Enabled schemas (blank = all)").(*tview.InputField).SetText("adl_dagster_prod, adl_dagster_dev_bobby")
		form.GetButton(0).InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), func(p tview.Primitive) { u.app.SetFocus(p) })
		if _, ok = u.config.Connections["IAM test"]; ok {
			validation = "old connection name remains"
			return
		}
		if u.config.Connections["Warehouse"].Str("connection_name") != "default" {
			validation = "Snowflake reference missing"
			return
		}
		u.settings()
		_, dialog = u.pages.GetFrontPage()
		form = findForm(dialog)
		form.GetFormItemByLabel("Rows per page").(*tview.InputField).SetText("250")
		form.GetButton(0).InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), func(p tview.Primitive) { u.app.SetFocus(p) })
		reloaded, err := appconfig.Load(u.config.FilePath(), false)
		if err != nil || reloaded.PageSize != 250 || len(reloaded.Connections["Warehouse"].Schemas()) != 2 {
			validation = "settings did not persist"
		}
	})
	select {
	case <-done:
		if validation != "" {
			t.Fatal(validation)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("form interaction stalled")
	}
}

func TestUIMouseSelectionAndTerminalClipboard(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	v := u.editor.Client()
	v.SetBufferLines(0, 0, -1, true, [][]byte{[]byte("alpha beta gamma")})
	var gutter int
	if err := v.ExecLua("return vim.fn.getwininfo(vim.api.nvim_get_current_win())[1].textoff", &gutter); err != nil {
		t.Fatal(err)
	}
	u.post(func() {
		x, y, _, _ := u.editor.GetInnerRect()
		screen.PostEventWait(tcell.NewEventMouse(x+gutter, y, tcell.Button1, 0))
		screen.PostEventWait(tcell.NewEventMouse(x+gutter+4, y, tcell.Button1, 0))
		screen.PostEventWait(tcell.NewEventMouse(x+gutter+4, y, tcell.ButtonNone, 0))
	})
	deadline := time.Now().Add(3 * time.Second)
	var mode string
	for time.Now().Before(deadline) {
		v.ExecLua("return vim.api.nvim_get_mode().mode", &mode)
		if mode == "v" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if mode != "v" {
		t.Fatalf("mouse drag did not select text, mode %q", mode)
	}
	screen.InjectKey(tcell.KeyRune, ' ', 0)
	screen.InjectKey(tcell.KeyRune, 'y', 0)
	waitUI(t, u, func() bool { return string(screen.GetClipboardData()) == "alpha" })
}

func TestUIEditorOSC52Clipboard(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	v := u.editor.Client()
	if err := v.SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 1;")}); err != nil {
		t.Fatal(err)
	}
	if err := v.Command("normal! yy"); err != nil {
		t.Fatal(err)
	}
	if got := string(screen.GetClipboardData()); got != "SELECT 1;\n" {
		t.Fatalf("linewise yank sent %q to the terminal", got)
	}

	for _, tc := range []struct {
		name      string
		clipboard []byte
		want      string
	}{
		{"terminal reply", []byte("SELECT 'café';\nSELECT 2;\n"), "SELECT 1;\nSELECT 'café';\nSELECT 2;"},
		{"no terminal reply", nil, "SELECT 1;\nSELECT 1;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen.SetClipboard(tc.clipboard)
			if err := v.SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 1;")}); err != nil {
				t.Fatal(err)
			}
			if err := v.Command("normal! p"); err != nil {
				t.Fatal(err)
			}
			lines, err := v.BufferLines(0, 0, -1, true)
			if err != nil {
				t.Fatal(err)
			}
			var text []string
			for _, line := range lines {
				text = append(text, string(line))
			}
			if got := strings.Join(text, "\n"); got != tc.want {
				t.Fatalf("put inserted %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUITableClipboard(t *testing.T) {
	u, screen, _ := startTestUI(t)
	value := strings.Repeat("café 雪 ", 30) + "\nsecond\tline"
	u.post(func() {
		u.closeDialog()
		r := &database.Result{Columns: []string{"long", "empty", "null"}, Rows: [][]database.Cell{{database.FormatCell(value), database.FormatCell(""), database.FormatCell(nil)}}}
		r.Prepare()
		u.table.SetResult(r)
		u.results.SwitchToPage("table")
		x, y, _, _ := u.table.GetInnerRect()
		screen.PostEventWait(tcell.NewEventMouse(x+8, y+1, tcell.Button1, 0))
		screen.PostEventWait(tcell.NewEventMouse(x+8, y+1, tcell.ButtonNone, 0))
	})
	waitUI(t, u, func() bool { return u.table.HasFocus() })
	screen.InjectKey(tcell.KeyRune, 'y', 0)
	waitUI(t, u, func() bool { return string(screen.GetClipboardData()) == value })

	screen.InjectKey(tcell.KeyRight, 0, 0)
	screen.InjectKey(tcell.KeyCtrlC, 0, 0)
	waitUI(t, u, func() bool { return len(screen.GetClipboardData()) == 0 })
	screen.InjectKey(tcell.KeyRight, 0, 0)
	screen.InjectKey(tcell.KeyCtrlC, 0, 0)
	waitUI(t, u, func() bool { return string(screen.GetClipboardData()) == "NULL" })

	u.post(func() { u.table.SetResult(nil); u.table.copyCell() })
	waitUI(t, u, func() bool { return u.table.result == nil && string(screen.GetClipboardData()) == "NULL" })
}
