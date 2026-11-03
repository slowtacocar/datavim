package editor

import (
	"github.com/gdamore/tcell/v2"
)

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
