package tui

import (
	"io"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"datavim/internal/workspace"
)

func TestTabNavigationEncodingsAndPicker(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.name == "Demo" && !u.busy && !u.modal })
	first := u.workspaceTab
	var second *workspaceTab
	u.post(func() { second = u.createTab(workspace.SavedTab{Connection: "Demo"}); u.activateTab(second) })
	waitUI(t, u, func() bool { return u.workspaceTab == second && second.editor.Ready() })
	screen.InjectKey(tcell.KeyRune, '[', tcell.ModCtrl)
	waitUI(t, u, func() bool { return u.workspaceTab == first })
	screen.InjectKey(tcell.KeyRune, ']', tcell.ModCtrl)
	waitUI(t, u, func() bool { return u.workspaceTab == second })
	screen.InjectKey(tcell.KeyRune, '[', tcell.ModCtrl)
	waitUI(t, u, func() bool { return u.workspaceTab == first })
	screen.InjectKey(tcell.KeyCtrlSpace, 0, 0)
	waitUI(t, u, func() bool { return u.tablePicker != nil })
	screen.InjectKey(tcell.KeyRune, ']', tcell.ModCtrl)
	waitUI(t, u, func() bool { return !u.modal && u.tablePicker == nil && u.workspaceTab == second })
	second.editor.Client().Command("startinsert")
	screen.InjectKey(tcell.KeyRune, '[', tcell.ModCtrl)
	waitUI(t, u, func() bool { return u.workspaceTab == first })
}

// Exercise real terminal decoding rather than only synthesized tcell events.
type keyTestTTY struct {
	reader *io.PipeReader
	writer *io.PipeWriter
}

func (t *keyTestTTY) Read(p []byte) (int, error)  { return t.reader.Read(p) }
func (t *keyTestTTY) Write(p []byte) (int, error) { return len(p), nil }
func (t *keyTestTTY) Start() error                { return nil }
func (t *keyTestTTY) Stop() error                 { return nil }
func (t *keyTestTTY) Drain() error                { return t.reader.Close() }
func (t *keyTestTTY) Close() error                { t.writer.Close(); return t.reader.Close() }
func (t *keyTestTTY) NotifyResize(func())         {}
func (t *keyTestTTY) WindowSize() (tcell.WindowSize, error) {
	return tcell.WindowSize{Width: 120, Height: 40}, nil
}
func TestTerminalTabArrowSequences(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	reader, writer := io.Pipe()
	tty := &keyTestTTY{reader, writer}
	defer tty.Close()
	screen, err := tcell.NewTerminfoScreenFromTty(tty)
	if err != nil {
		t.Fatal(err)
	}
	if err = screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	events := make(chan *tcell.EventKey, 8)
	go func() {
		for {
			e := screen.PollEvent()
			if e == nil {
				return
			}
			if key, ok := e.(*tcell.EventKey); ok {
				events <- normalizeNavigationKey(key)
			}
		}
	}()
	for _, tc := range []struct {
		sequence string
		key      tcell.Key
		mod      tcell.ModMask
	}{
		{"\x1b[1;5D", tcell.KeyLeft, tcell.ModCtrl}, {"\x1b[1;5C", tcell.KeyRight, tcell.ModCtrl},
		{"\x1b[57350;5u", tcell.KeyLeft, tcell.ModCtrl}, {"\x1b[57351;5u", tcell.KeyRight, tcell.ModCtrl},
		{"\x1b[13;2u", tcell.KeyEnter, tcell.ModShift},
		{"\x1b[91;5u", tcell.KeyRune, tcell.ModCtrl}, {"\x1b[93;5u", tcell.KeyRune, tcell.ModCtrl},
		{"\x1b[27;5;91~", tcell.KeyRune, tcell.ModCtrl}, {"\x1b[27;5;93~", tcell.KeyRune, tcell.ModCtrl},
		{"\x1b[27;2;13~", tcell.KeyEnter, tcell.ModShift},
	} {
		if _, err = writer.Write([]byte(tc.sequence)); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-events:
			if got.Key() != tc.key || got.Modifiers()&tc.mod == 0 {
				t.Fatalf("%q decoded as %s", tc.sequence, got.Name())
			}
			if got.Key() == tcell.KeyRune && tabCycleDirection(got) == 0 {
				t.Fatalf("bracket shortcut not recognized: %s", got.Name())
			}
		case <-time.After(time.Second):
			t.Fatalf("no key decoded for %q", tc.sequence)
		}
	}
}
