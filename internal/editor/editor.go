package editor

import (
	"context"
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/neovim/go-client/nvim"
	"github.com/rivo/tview"

	"datavim/internal/theme"
	"datavim/internal/workspace"
)

type gridCell struct {
	text string
	hl   int
}
type Editor struct {
	*tview.Box
	mu                                  sync.RWMutex
	client                              *nvim.Nvim
	cells                               [][]gridCell
	highlights                          map[int]map[string]any
	styles                              map[int]tcell.Style
	fg, bg                              tcell.Color
	width, height, cursorRow, cursorCol int
	cursorModes                         []map[string]any
	cursorMode                          int
	cursorStylesEnabled, cursorBusy     bool
	ready                               bool
	mouseButton                         string
	redraw                              func()
	results                             func()
	clipboard                           func(string)
	clipboardRead                       func() (string, bool)
	changed                             func(workspace.BufferSnapshot)
	initial                             workspace.BufferSnapshot
	exited                              func()
	cancel                              context.CancelFunc
}

func New() *Editor {
	e := &Editor{Box: tview.NewBox(), highlights: map[int]map[string]any{}, styles: map[int]tcell.Style{}, fg: theme.Foreground, bg: theme.Background}
	e.SetBorder(true).SetTitle(" SQL · Neovim ").SetBorderColor(theme.BorderColor).SetBackgroundColor(theme.Background)
	return e
}

type Options struct {
	Initial         workspace.BufferSnapshot
	OnRedraw        func()
	OnResults       func()
	OnClipboard     func(string)
	OnClipboardRead func() (string, bool)
	OnChange        func(workspace.BufferSnapshot)
	OnExit          func()
}

// Configure sets the initial buffer and callbacks before Start is called.
func (e *Editor) Configure(o Options) {
	e.initial = o.Initial
	e.redraw = o.OnRedraw
	e.results = o.OnResults
	e.clipboard = o.OnClipboard
	e.clipboardRead = o.OnClipboardRead
	e.changed = o.OnChange
	e.exited = o.OnExit
}
func (e *Editor) InitialSnapshot() workspace.BufferSnapshot { return e.initial }
