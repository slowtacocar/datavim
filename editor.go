package main

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"datavim/internal/editorassets"
	"github.com/gdamore/tcell/v2"
	"github.com/neovim/go-client/nvim"
	"github.com/rivo/tview"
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
	changed                             func(BufferSnapshot)
	initial                             BufferSnapshot
	exited                              func()
	cancel                              context.CancelFunc
}

func newEditor() *Editor {
	e := &Editor{Box: tview.NewBox(), highlights: map[int]map[string]any{}, styles: map[int]tcell.Style{}, fg: foreground, bg: background}
	e.SetBorder(true).SetTitle(" SQL · Neovim ").SetBorderColor(borderColor).SetBackgroundColor(background)
	return e
}
func (e *Editor) Start(ctx context.Context, full bool, width, height int) error {
	ctx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.cancel = cancel
	e.mu.Unlock()
	args := []string{"--embed", "-n"}
	if !full {
		path, err := editorassets.Install()
		if err != nil {
			return err
		}
		args = append(args, "--clean", "-u", path)
	}
	v, err := nvim.NewChildProcess(nvim.ChildProcessContext(ctx), nvim.ChildProcessArgs(args...), nvim.ChildProcessServe(false), nvim.ChildProcessLogf(func(string, ...any) {}))
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.client = v
	e.mu.Unlock()
	if err = v.RegisterHandler("redraw", func(updates ...[]any) { e.handleRedraw(updates) }); err != nil {
		return err
	}
	v.RegisterHandler("datavim.results", func() {
		if e.results != nil {
			e.results()
		}
	})
	v.RegisterHandler("datavim.clipboard", func(text string) {
		if e.clipboard != nil {
			e.clipboard(text)
		}
	})
	v.RegisterHandler("datavim.buffer", func(lines []string, filename string, row, col int, modified bool, revision int) {
		if e.changed != nil {
			e.changed(BufferSnapshot{Lines: lines, Filename: filename, Cursor: [2]int{row, col}, Modified: modified, Revision: revision})
		}
	})
	go func() {
		v.Serve()
		if ctx.Err() == nil && e.exited != nil {
			e.exited()
		}
	}()
	w := max(1, width)
	h := max(1, height)
	if err = v.AttachUI(w, h, map[string]any{"rgb": true, "ext_linegrid": true}); err != nil {
		return err
	}
	lines := make([][]byte, len(e.initial.Lines))
	for i, line := range e.initial.Lines {
		lines[i] = []byte(line)
	}
	if len(lines) == 0 {
		lines = [][]byte{[]byte("")}
	}
	if e.initial.Filename != "" {
		if err = v.SetBufferName(0, e.initial.Filename); err != nil {
			return err
		}
	}
	if err = v.SetBufferLines(0, 0, -1, true, lines); err != nil {
		return err
	}
	if err = v.Command("setlocal filetype=sql nomodified"); err != nil {
		return err
	}
	if e.initial.Modified {
		v.Command("setlocal modified")
	}
	if e.initial.Cursor[0] > 0 {
		v.SetWindowCursor(0, [2]int{min(e.initial.Cursor[0], len(lines)), max(0, e.initial.Cursor[1])})
	}
	if err = v.ExecLua(`
      local function snapshot()
        if vim.bo.buftype ~= '' then return end
        local pos=vim.api.nvim_win_get_cursor(0)
        vim.g.datavim_snapshot_revision=(vim.g.datavim_snapshot_revision or 0)+1
        vim.rpcnotify(1,'datavim.buffer',vim.api.nvim_buf_get_lines(0,0,-1,false),vim.api.nvim_buf_get_name(0),pos[1],pos[2],vim.bo.modified,vim.g.datavim_snapshot_revision)
      end
      local pending=false
      local group=vim.api.nvim_create_augroup('DatavimWorkspace',{clear=true})
      vim.api.nvim_create_autocmd({'TextChanged','TextChangedI','TextChangedP','InsertLeave','BufEnter','BufFilePost'}, {group=group,callback=function()
        if pending then return end
        pending=true
        vim.defer_fn(function() pending=false; snapshot() end,300)
      end})
      vim.api.nvim_create_autocmd({'BufLeave','VimLeavePre'},{group=group,callback=snapshot})
    `, nil); err != nil {
		return err
	}
	e.mu.Lock()
	e.ready = true
	e.width = w
	e.height = h
	e.mu.Unlock()
	if e.redraw != nil {
		e.redraw()
	}
	return nil
}
func (e *Editor) Snapshot() (BufferSnapshot, error) {
	var state BufferSnapshot
	err := e.Client().ExecLua(`vim.g.datavim_snapshot_revision=(vim.g.datavim_snapshot_revision or 0)+1; return {lines=vim.api.nvim_buf_get_lines(0,0,-1,false),filename=vim.api.nvim_buf_get_name(0),cursor=vim.api.nvim_win_get_cursor(0),modified=vim.bo.modified,revision=vim.g.datavim_snapshot_revision}`, &state)
	return state, err
}
func (e *Editor) Close() {
	e.mu.RLock()
	cancel := e.cancel
	e.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if v := e.Client(); v != nil {
		v.Close()
	}
}
func (e *Editor) Client() *nvim.Nvim { e.mu.RLock(); defer e.mu.RUnlock(); return e.client }
func (e *Editor) Ready() bool        { e.mu.RLock(); defer e.mu.RUnlock(); return e.ready }
func integer(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case uint64:
		return int(n)
	case int32:
		return int(n)
	case uint32:
		return int(n)
	default:
		return 0
	}
}
func array(v any) []any { a, _ := v.([]any); return a }
func stringMap(value any) map[string]any {
	if result, ok := value.(map[string]any); ok {
		return result
	}
	result := map[string]any{}
	if generic, ok := value.(map[any]any); ok {
		for k, v := range generic {
			if key, ok := k.(string); ok {
				result[key] = v
			}
		}
	}
	return result
}
func (e *Editor) style(attrs map[string]any) tcell.Style {
	s := tcell.StyleDefault.Foreground(e.fg).Background(e.bg)
	if v, ok := attrs["foreground"]; ok {
		s = s.Foreground(tcell.NewHexColor(int32(integer(v))))
	}
	if v, ok := attrs["background"]; ok {
		s = s.Background(tcell.NewHexColor(int32(integer(v))))
	}
	for key, value := range attrs {
		on, _ := value.(bool)
		switch key {
		case "bold":
			s = s.Bold(on)
		case "italic":
			s = s.Italic(on)
		case "underline":
			s = s.Underline(on)
		case "reverse":
			s = s.Reverse(on)
		case "strikethrough":
			s = s.StrikeThrough(on)
		}
	}
	return s
}
func (e *Editor) handleRedraw(updates [][]any) {
	e.mu.Lock()
	flush := false
	for _, update := range updates {
		if len(update) == 0 {
			continue
		}
		name, _ := update[0].(string)
		for _, raw := range update[1:] {
			args := array(raw)
			switch name {
			case "mode_info_set":
				e.cursorStylesEnabled, _ = args[0].(bool)
				e.cursorModes = nil
				for _, mode := range array(args[1]) {
					e.cursorModes = append(e.cursorModes, stringMap(mode))
				}
			case "mode_change":
				e.cursorMode = integer(args[1])
			case "busy_start":
				e.cursorBusy = true
			case "busy_stop":
				e.cursorBusy = false
			case "grid_resize":
				w, h := integer(args[1]), integer(args[2])
				cells := make([][]gridCell, h)
				for y := range cells {
					cells[y] = make([]gridCell, w)
					if y < len(e.cells) {
						copy(cells[y], e.cells[y])
					}
				}
				e.cells = cells
			case "grid_clear":
				for y := range e.cells {
					clear(e.cells[y])
				}
			case "default_colors_set":
				if n := integer(args[0]); n >= 0 {
					e.fg = tcell.NewHexColor(int32(n))
				}
				if n := integer(args[1]); n >= 0 {
					e.bg = tcell.NewHexColor(int32(n))
				}
				e.styles[0] = e.style(nil)
				for id, attrs := range e.highlights {
					e.styles[id] = e.style(attrs)
				}
			case "hl_attr_define":
				id := integer(args[0])
				attrs, _ := args[1].(map[string]any)
				if attrs == nil {
					attrs = map[string]any{}
					if generic, ok := args[1].(map[any]any); ok {
						for k, v := range generic {
							if key, ok := k.(string); ok {
								attrs[key] = v
							}
						}
					}
				}
				e.highlights[id] = attrs
				e.styles[id] = e.style(attrs)
			case "grid_cursor_goto":
				e.cursorRow = integer(args[1])
				e.cursorCol = integer(args[2])
			case "grid_line":
				row, col := integer(args[1]), integer(args[2])
				hl := 0
				for _, rawCell := range array(args[3]) {
					cell := array(rawCell)
					if len(cell) < 1 {
						continue
					}
					text, _ := cell[0].(string)
					if len(cell) > 1 {
						hl = integer(cell[1])
					}
					count := 1
					if len(cell) > 2 {
						count = integer(cell[2])
					}
					for i := 0; i < count; i++ {
						if row >= 0 && row < len(e.cells) && col >= 0 && col < len(e.cells[row]) {
							e.cells[row][col] = gridCell{text, hl}
						}
						col++
					}
				}
			case "grid_scroll":
				top, bottom, left, right, rows, cols := integer(args[1]), integer(args[2]), integer(args[3]), integer(args[4]), integer(args[5]), integer(args[6])
				old := make([][]gridCell, len(e.cells))
				for y := range old {
					old[y] = append([]gridCell(nil), e.cells[y]...)
				}
				for y := top; y < bottom; y++ {
					for x := left; x < right; x++ {
						sourceY, sourceX := y+rows, x+cols
						if sourceY >= top && sourceY < bottom && sourceX >= left && sourceX < right {
							e.cells[y][x] = old[sourceY][sourceX]
						} else {
							e.cells[y][x] = gridCell{}
						}
					}
				}
			case "flush":
				flush = true
			}
		}
	}
	e.mu.Unlock()
	if flush && e.redraw != nil {
		e.redraw()
	}
}
func (e *Editor) Draw(screen tcell.Screen) {
	if e.HasFocus() {
		e.SetBorderColor(focusColor)
	} else {
		e.SetBorderColor(borderColor)
	}
	e.Box.DrawForSubclass(screen, e)
	x, y, w, h := e.GetInnerRect()
	e.mu.Lock()
	resize := e.ready && (w != e.width || h != e.height) && w > 0 && h > 0
	v := e.client
	if resize {
		e.width = w
		e.height = h
	}
	e.mu.Unlock()
	if resize {
		go v.TryResizeUI(w, h)
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	for row := 0; row < min(h, len(e.cells)); row++ {
		for col := 0; col < min(w, len(e.cells[row])); col++ {
			cell := e.cells[row][col]
			text := cell.text
			if text == "" {
				if col > 0 && e.cells[row][col-1].text != "" {
					continue
				}
				text = " "
			}
			runes := []rune(text)
			if len(runes) == 0 {
				continue
			}
			style, ok := e.styles[cell.hl]
			if !ok {
				style = tcell.StyleDefault.Foreground(e.fg).Background(e.bg)
			}
			screen.SetContent(x+col, y+row, runes[0], runes[1:], style)
		}
	}
	if e.HasFocus() && e.ready && !e.cursorBusy && e.cursorRow >= 0 && e.cursorRow < h && e.cursorCol >= 0 && e.cursorCol < w {
		style, color := e.cursorAppearance()
		screen.SetCursorStyle(style, color)
		screen.ShowCursor(x+e.cursorCol, y+e.cursorRow)
	}
}

// Called with the editor grid lock held. The terminal renders the cursor, so
// Neovim's block/bar/underline settings work without replacing the text cell.
func (e *Editor) cursorAppearance() (tcell.CursorStyle, tcell.Color) {
	if !e.cursorStylesEnabled {
		return tcell.CursorStyleDefault, tcell.ColorDefault
	}
	style := tcell.CursorStyleSteadyBlock
	color := e.fg
	if e.cursorMode < 0 || e.cursorMode >= len(e.cursorModes) {
		return style, color
	}
	mode := e.cursorModes[e.cursorMode]
	blink := integer(mode["blinkon"]) > 0 && integer(mode["blinkoff"]) > 0
	switch mode["cursor_shape"] {
	case "vertical":
		if blink {
			style = tcell.CursorStyleBlinkingBar
		} else {
			style = tcell.CursorStyleSteadyBar
		}
	case "horizontal":
		if blink {
			style = tcell.CursorStyleBlinkingUnderline
		} else {
			style = tcell.CursorStyleSteadyUnderline
		}
	default:
		if blink {
			style = tcell.CursorStyleBlinkingBlock
		}
	}
	if attrs, ok := e.highlights[integer(mode["attr_id"])]; ok {
		if value, ok := attrs["background"]; ok {
			color = tcell.NewHexColor(int32(integer(value)))
		}
	}
	return style, color
}
func nvimKey(event *tcell.EventKey) string {
	modifiers := event.Modifiers()
	prefix := ""
	if modifiers&tcell.ModCtrl != 0 {
		prefix += "C-"
	}
	if modifiers&tcell.ModAlt != 0 {
		prefix += "M-"
	}
	if modifiers&tcell.ModShift != 0 {
		prefix += "S-"
	}
	if event.Key() == tcell.KeyRune {
		r := event.Rune()
		if prefix == "" {
			return strings.ReplaceAll(string(r), "<", "<lt>")
		}
		if r == ' ' {
			return "<" + prefix + "Space>"
		}
		return "<" + prefix + string(r) + ">"
	}
	names := map[tcell.Key]string{tcell.KeyEnter: "CR", tcell.KeyEscape: "Esc", tcell.KeyBackspace: "BS", tcell.KeyBackspace2: "BS", tcell.KeyTab: "Tab", tcell.KeyBacktab: "S-Tab", tcell.KeyDelete: "Del", tcell.KeyInsert: "Insert", tcell.KeyUp: "Up", tcell.KeyDown: "Down", tcell.KeyLeft: "Left", tcell.KeyRight: "Right", tcell.KeyHome: "Home", tcell.KeyEnd: "End", tcell.KeyPgUp: "PageUp", tcell.KeyPgDn: "PageDown"}
	if name, ok := names[event.Key()]; ok {
		return "<" + prefix + name + ">"
	}
	if event.Key() >= tcell.KeyCtrlA && event.Key() <= tcell.KeyCtrlZ {
		return fmt.Sprintf("<C-%c>", 'a'+rune(event.Key()-tcell.KeyCtrlA))
	}
	return ""
}
func (e *Editor) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return e.WrapInputHandler(func(event *tcell.EventKey, focus func(tview.Primitive)) {
		if !e.Ready() {
			return
		}
		if key := nvimKey(event); key != "" {
			e.Client().Input(key)
		}
	})
}
func (e *Editor) PasteHandler() func(string, func(tview.Primitive)) {
	return e.WrapPasteHandler(func(text string, focus func(tview.Primitive)) {
		if e.Ready() {
			var ok bool
			e.Client().ExecLua("return vim.api.nvim_paste(...)", &ok, text, false, -1)
		}
	})
}
func (e *Editor) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return e.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		mx, my := event.Position()
		if !e.InRect(mx, my) && e.mouseButton == "" {
			return false, nil
		}
		if !e.Ready() {
			return true, nil
		}
		x, y, w, h := e.GetInnerRect()
		row, col := min(max(0, my-y), max(0, h-1)), min(max(0, mx-x), max(0, w-1))
		mod := ""
		if event.Modifiers()&tcell.ModShift != 0 {
			mod += "S-"
		}
		if event.Modifiers()&tcell.ModCtrl != 0 {
			mod += "C-"
		}
		mod = strings.TrimSuffix(mod, "-")
		v := e.Client()
		switch action {
		case tview.MouseScrollDown:
			v.InputMouse("wheel", "down", mod, 0, row, col)
		case tview.MouseScrollUp:
			v.InputMouse("wheel", "up", mod, 0, row, col)
		case tview.MouseScrollLeft:
			v.InputMouse("wheel", "left", mod, 0, row, col)
		case tview.MouseScrollRight:
			v.InputMouse("wheel", "right", mod, 0, row, col)
		case tview.MouseLeftDown, tview.MouseMiddleDown, tview.MouseRightDown:
			focus(e)
			button := "left"
			if action == tview.MouseMiddleDown {
				button = "middle"
			}
			if action == tview.MouseRightDown {
				button = "right"
			}
			e.mouseButton = button
			v.InputMouse(button, "press", mod, 0, row, col)
			return true, e
		case tview.MouseMove:
			if e.mouseButton != "" {
				v.InputMouse(e.mouseButton, "drag", mod, 0, row, col)
				return true, e
			}
		case tview.MouseLeftUp, tview.MouseMiddleUp, tview.MouseRightUp:
			if e.mouseButton != "" {
				v.InputMouse(e.mouseButton, "release", mod, 0, row, col)
			}
			e.mouseButton = ""
			return true, nil
		}
		return true, nil
	})
}
