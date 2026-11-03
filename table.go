package main

import (
	"fmt"
	"sort"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

var (
	background    = tcell.NewHexColor(0x111722)
	foreground    = tcell.NewHexColor(0xcad3e0)
	baseStyle     = tcell.StyleDefault.Background(background).Foreground(foreground)
	headerStyle   = baseStyle.Background(tcell.NewHexColor(0x243147)).Foreground(tcell.NewHexColor(0xb8d5ff)).Bold(true)
	selectedStyle = baseStyle.Background(tcell.NewHexColor(0x345789)).Foreground(tcell.ColorWhite)
	borderColor   = tcell.NewHexColor(0x35445c)
	focusColor    = tcell.NewHexColor(0x7aa2f7)
)

func boundedWidth(text string) int {
	g := uniseg.NewGraphemes(text)
	n := 0
	for n < 64 && g.Next() {
		n += g.Width()
	}
	return min(n, 64)
}
func (r *Result) prepare() {
	r.Widths = make([]int, len(r.Columns))
	r.Offsets = make([]int, len(r.Columns)+1)
	for c, name := range r.Columns {
		w := max(4, boundedWidth(name))
		for _, row := range r.Rows {
			if c < len(row) {
				w = max(w, boundedWidth(row[c].Text))
			}
			if w >= 64 {
				break
			}
		}
		r.Widths[c] = w + 3
		r.Offsets[c+1] = r.Offsets[c] + r.Widths[c]
	}
}
func clearRect(screen tcell.Screen, x, y, w, h int, style tcell.Style) {
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			screen.SetContent(col, row, ' ', nil, style)
		}
	}
}

// putClip never visits offscreen columns and stops scanning a value at the right
// edge. Work per frame is bounded by the visible terminal cells.
func putClip(screen tcell.Screen, text string, x, y, left, right int, style tcell.Style) {
	g := uniseg.NewGraphemes(text)
	for x < right && g.Next() {
		width := g.Width()
		runes := g.Runes()
		if x >= left && x+width <= right && len(runes) > 0 {
			if runes[0] >= 32 {
				screen.SetContent(x, y, runes[0], runes[1:], style)
			}
		}
		x += width
	}
}

type VirtualTable struct {
	rowMarks map[int]string
	*tview.Box
	result        *Result
	top, left     int
	row, col      int
	drag          string
	onFocusEditor func()
	onPage        func(int)
	onCopy        func(string)
}

func newTable() *VirtualTable {
	t := &VirtualTable{Box: tview.NewBox()}
	t.SetBorder(true).SetTitle(" Results ").SetBorderColor(borderColor).SetBackgroundColor(background)
	return t
}
func (t *VirtualTable) SetResult(r *Result) {
	t.result = r
	t.top = 0
	t.left = 0
	t.row = 0
	t.col = 0
}
func (t *VirtualTable) dimensions() (int, int, int, int, int, int) {
	x, y, w, h := t.GetInnerRect()
	gutter := 7
	return x, y, w, h, max(0, w-gutter-1), max(0, h-2)
}
func (t *VirtualTable) clamp() {
	_, _, _, _, vw, vh := t.dimensions()
	if t.result == nil {
		t.top = 0
		t.left = 0
		return
	}
	t.top = min(max(0, t.top), max(0, len(t.result.Rows)-vh))
	total := 0
	if len(t.result.Offsets) > 0 {
		total = t.result.Offsets[len(t.result.Columns)]
	}
	t.left = min(max(0, t.left), max(0, total-vw))
}
func (t *VirtualTable) Draw(screen tcell.Screen) {
	if t.HasFocus() {
		t.SetBorderColor(focusColor)
	} else {
		t.SetBorderColor(borderColor)
	}
	t.Box.DrawForSubclass(screen, t)
	x, y, w, h, vw, vh := t.dimensions()
	clearRect(screen, x, y, w, h, baseStyle)
	if w < 10 || h < 3 {
		return
	}
	t.clamp()
	r := t.result
	if r == nil {
		putClip(screen, "Run a query to see results", x+1, y+1, x, x+w, baseStyle)
		return
	}
	if len(r.Columns) == 0 {
		putClip(screen, fmt.Sprintf("Statement completed · %d rows affected", r.Affected), x+1, y+1, x, x+w, baseStyle)
		return
	}
	clearRect(screen, x, y, w, 1, headerStyle)
	putClip(screen, "#", x+1, y, x, x+6, headerStyle)
	first := sort.Search(len(r.Columns), func(c int) bool { return r.Offsets[c+1] > t.left })
	for c := first; c < len(r.Columns) && r.Offsets[c]-t.left < vw; c++ {
		cx := x + 7 + r.Offsets[c] - t.left
		right := min(x+7+vw, cx+r.Widths[c]-1)
		putClip(screen, r.Columns[c], cx+1, y, x+7, right, headerStyle)
		for vr := 0; vr < vh && t.top+vr < len(r.Rows); vr++ {
			rowIndex := t.top + vr
			style := baseStyle
			if rowIndex%2 == 1 {
				style = style.Background(tcell.NewHexColor(0x182131))
			}
			style = editStyle(style, t.rowMarks[rowIndex])
			if t.HasFocus() && rowIndex == t.row && c == t.col {
				style = selectedStyle
			}
			start := max(x+7, cx)
			for col := start; col < right; col++ {
				screen.SetContent(col, y+1+vr, ' ', nil, style)
			}
			if c < len(r.Rows[rowIndex]) {
				cell := r.Rows[rowIndex][c]
				if cell.Null {
					style = style.Foreground(tcell.NewHexColor(0x718096)).Italic(true)
				}
				putClip(screen, cell.Text, cx+1, y+1+vr, x+7, right, style)
			}
			separator := cx + r.Widths[c] - 1
			if separator >= x+7 && separator < x+7+vw {
				screen.SetContent(separator, y+1+vr, '│', nil, baseStyle.Foreground(borderColor))
			}
		}
	}
	for vr := 0; vr < vh && t.top+vr < len(r.Rows); vr++ {
		rowIndex := t.top + vr
		marker := ""
		switch t.rowMarks[rowIndex] {
		case "update":
			marker = "*"
		case "insert":
			marker = "+"
		case "delete":
			marker = "-"
		}
		label := fmt.Sprintf("%6d", r.RowOffset+rowIndex+1)
		if marker != "" {
			label = marker + fmt.Sprintf("%5d", r.RowOffset+rowIndex+1)
		}
		putClip(screen, label, x, y+1+vr, x, x+6, baseStyle.Foreground(tcell.NewHexColor(0x718096)))
	}
	total := r.Offsets[len(r.Columns)]
	scrollStyle := baseStyle.Foreground(borderColor)
	if len(r.Rows) > vh {
		size := max(1, vh*vh/len(r.Rows))
		position := t.top * (vh - size) / max(1, len(r.Rows)-vh)
		for i := 0; i < vh; i++ {
			ch := '│'
			if i >= position && i < position+size {
				ch = '█'
			}
			screen.SetContent(x+w-1, y+1+i, ch, nil, scrollStyle)
		}
	}
	if total > vw {
		size := max(1, vw*vw/total)
		position := t.left * (vw - size) / max(1, total-vw)
		for i := 0; i < vw; i++ {
			ch := '─'
			if i >= position && i < position+size {
				ch = '━'
			}
			screen.SetContent(x+7+i, y+h-1, ch, nil, scrollStyle)
		}
	}
}
func (t *VirtualTable) ensureSelected() {
	if t.result == nil {
		return
	}
	r := t.result
	_, _, _, _, vw, vh := t.dimensions()
	t.row = min(max(0, t.row), max(0, len(r.Rows)-1))
	t.col = min(max(0, t.col), max(0, len(r.Columns)-1))
	if t.row < t.top {
		t.top = t.row
	}
	if t.row >= t.top+vh {
		t.top = t.row - vh + 1
	}
	if len(r.Columns) > 0 {
		if r.Offsets[t.col] < t.left {
			t.left = r.Offsets[t.col]
		}
		if r.Offsets[t.col+1] > t.left+vw {
			t.left = r.Offsets[t.col+1] - vw
		}
	}
	t.clamp()
}
func (t *VirtualTable) copyCell() {
	if t.result == nil || t.row < 0 || t.row >= len(t.result.Rows) {
		return
	}
	row := t.result.Rows[t.row]
	if t.col < 0 || t.col >= len(row) || t.onCopy == nil {
		return
	}
	cell := row[t.col]
	text := cell.Text
	if cell.RawText != "" {
		text = cell.RawText
	}
	t.onCopy(text)
}

func (t *VirtualTable) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return t.WrapInputHandler(func(e *tcell.EventKey, focus func(tview.Primitive)) {
		_, _, _, _, vw, vh := t.dimensions()
		switch e.Key() {
		case tcell.KeyUp:
			t.row--
		case tcell.KeyDown:
			t.row++
		case tcell.KeyLeft:
			t.col--
		case tcell.KeyRight:
			t.col++
		case tcell.KeyPgDn:
			t.row += max(1, vh)
		case tcell.KeyPgUp:
			t.row -= max(1, vh)
		case tcell.KeyHome:
			t.left = 0
			t.top = 0
			t.row = 0
			t.col = 0
		case tcell.KeyEnd:
			if t.result != nil {
				t.row = len(t.result.Rows) - 1
			}
		case tcell.KeyCtrlC:
			t.copyCell()
			return
		case tcell.KeyRune:
			if e.Rune() == 'y' {
				t.copyCell()
				return
			}
			if t.onPage != nil {
				if e.Rune() == ']' {
					t.onPage(1)
				}
				if e.Rune() == '[' {
					t.onPage(-1)
				}
			}
			return
		case tcell.KeyCtrlK:
			if t.onFocusEditor != nil {
				t.onFocusEditor()
			}
			return
		default:
			if e.Modifiers()&tcell.ModShift != 0 {
				t.left += vw / 2
			}
			return
		}
		t.ensureSelected()
	})
}
func (t *VirtualTable) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return t.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		mx, my := event.Position()
		x, y, w, h, vw, vh := t.dimensions()
		if !t.InRect(mx, my) && t.drag == "" {
			return false, nil
		}
		switch action {
		case tview.MouseScrollDown:
			if event.Modifiers()&tcell.ModShift != 0 {
				t.left += 6
			} else {
				t.top++
			}
		case tview.MouseScrollUp:
			if event.Modifiers()&tcell.ModShift != 0 {
				t.left -= 6
			} else {
				t.top--
			}
		case tview.MouseScrollRight:
			t.left += 6
		case tview.MouseScrollLeft:
			t.left -= 6
		case tview.MouseLeftDown:
			focus(t)
			if t.result != nil {
				if mx == x+w-1 && my > y {
					t.drag = "vertical"
				} else if my == y+h-1 && mx >= x+7 {
					t.drag = "horizontal"
				} else if my > y && mx >= x+7 {
					t.row = t.top + my - y - 1
					t.col = sort.Search(len(t.result.Columns), func(c int) bool { return t.result.Offsets[c+1] > t.left+mx-x-7 })
				}
			}
		case tview.MouseLeftUp:
			t.drag = ""
			return true, nil
		}
		if t.result != nil {
			if t.drag == "vertical" {
				t.top = (my - y - 1) * max(0, len(t.result.Rows)-vh) / max(1, vh-1)
			}
			if t.drag == "horizontal" {
				t.left = (mx - x - 7) * max(0, t.result.Offsets[len(t.result.Columns)]-vw) / max(1, vw-1)
			}
		}
		t.clamp()
		if t.drag != "" {
			return true, t
		}
		return true, nil
	})
}
