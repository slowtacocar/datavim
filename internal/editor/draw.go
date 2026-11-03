package editor

import (
	"github.com/gdamore/tcell/v2"

	"datavim/internal/theme"
)

func (e *Editor) Draw(screen tcell.Screen) {
	if e.HasFocus() {
		e.SetBorderColor(theme.FocusColor)
	} else {
		e.SetBorderColor(theme.BorderColor)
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
