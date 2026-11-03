package editor

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"datavim/internal/testutil"
)

func TestEmbeddedNeovimLightConfig(t *testing.T) {
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("Neovim not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	editor := New()
	editor.SetRect(0, 0, 100, 24)
	if err := editor.Start(ctx, false, 98, 22); err != nil {
		t.Fatal(err)
	}
	defer editor.Close()
	v := editor.Client()
	lines, err := v.BufferLines(0, 0, -1, true)
	if err != nil || len(lines) != 1 || len(lines[0]) != 0 {
		t.Fatalf("scratch buffer: %q %v", lines, err)
	}
	var state map[string]any
	if err = v.ExecLua(`return {leader=vim.g.mapleader, mouse=vim.o.mouse, relative=vim.o.relativenumber, theme=vim.g.colors_name, messages=vim.fn.execute('messages'), lazy=package.loaded.lazy ~= nil}`, &state); err != nil {
		t.Fatal(err)
	}
	if state["leader"] != " " || state["mouse"] != "a" || state["relative"] != true || state["theme"] != "modus" || state["lazy"] != false {
		t.Fatalf("wrong config: %v", state)
	}
	if strings.Contains(state["messages"].(string), "Error") {
		t.Fatal(state["messages"])
	}
	if _, err = v.Input("iSELECT (1);<Esc>"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	lines, err = v.BufferLines(0, 0, -1, true)
	if err != nil || string(lines[0]) != "SELECT (1);" {
		t.Fatalf("editing: %q %v", lines, err)
	}
	screen := testutil.Simulation(t, 100, 24)
	editor.Draw(screen)
	editor.mu.RLock()
	defer editor.mu.RUnlock()
	if len(editor.cells) == 0 {
		t.Fatal("no UI grid received")
	}
}
func TestNvimInputKeys(t *testing.T) {
	cases := []struct {
		event *tcell.EventKey
		want  string
	}{{tcell.NewEventKey(tcell.KeyCtrlK, 0, tcell.ModCtrl), "<C-k>"}, {tcell.NewEventKey(tcell.KeyRune, '<', 0), "<lt>"}, {tcell.NewEventKey(tcell.KeyEnter, 0, 0), "<CR>"}, {tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModCtrl), "<C-Up>"}}
	for _, c := range cases {
		if got := nvimKey(c.event); got != c.want {
			t.Errorf("%v = %q, want %q", c.event, got, c.want)
		}
	}
}

type cursorScreen struct {
	tcell.SimulationScreen
	style tcell.CursorStyle
}

func (s *cursorScreen) SetCursorStyle(style tcell.CursorStyle, color ...tcell.Color) {
	s.style = style
	s.SimulationScreen.SetCursorStyle(style, color...)
}
func TestEmbeddedCursorTracksNeovimModes(t *testing.T) {
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("Neovim not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	editor := New()
	editor.SetRect(0, 0, 100, 24)
	editor.Focus(nil)
	if err := editor.Start(ctx, false, 98, 22); err != nil {
		t.Fatal(err)
	}
	defer editor.Close()
	v := editor.Client()
	if err := v.Command("set guicursor=n-v-c:block,i-ci:ver25,r-cr:hor20,a:blinkon0"); err != nil {
		t.Fatal(err)
	}
	screen := &cursorScreen{SimulationScreen: testutil.Simulation(t, 100, 24)}
	check := func(want tcell.CursorStyle) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			editor.mu.RLock()
			style, _ := editor.cursorAppearance()
			editor.mu.RUnlock()
			if style == want {
				screen.HideCursor()
				editor.Draw(screen)
				screen.Show()
				if screen.style != want {
					t.Fatalf("terminal cursor style %v, want %v", screen.style, want)
				}
				x, y, visible := screen.GetCursor()
				if !visible || x < 1 || y < 1 {
					t.Fatal("terminal cursor not placed inside editor")
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("Neovim cursor did not change to style %v", want)
	}
	check(tcell.CursorStyleSteadyBlock)
	v.Input("i")
	check(tcell.CursorStyleSteadyBar)
	v.Input("<Esc>R")
	check(tcell.CursorStyleSteadyUnderline)
	v.Input("<Esc>")
	check(tcell.CursorStyleSteadyBlock)
}
