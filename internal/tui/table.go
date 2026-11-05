package tui

import (
	"fmt"
	"sort"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
	"datavim/internal/theme"
)

type virtualTable struct {
	rowMarks map[int]string
	*tview.Box
	result        *database.Result
	top, left     int
	row, col      int
	drag          string
	onFocusEditor func()
	onPage        func(int)
	onCopy        func(string)
	onPaste       func(string)
}

func newTable() *virtualTable {
	t := &virtualTable{Box: tview.NewBox()}
	t.SetBorder(true).SetTitle(" Results ").SetBorderColor(theme.BorderColor).SetBackgroundColor(theme.Background)
	return t
}
func (t *virtualTable) SetResult(r *database.Result) {
	t.result = r
	t.top = 0
	t.left = 0
	t.row = 0
	t.col = 0
}
func (t *virtualTable) dimensions() (int, int, int, int, int, int) {
	x, y, w, h := t.GetInnerRect()
	gutter := 7
	return x, y, w, h, max(0, w-gutter-1), max(0, h-2)
}
func (t *virtualTable) clamp() {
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
func (t *virtualTable) Draw(screen tcell.Screen) {
	if t.HasFocus() {
		t.SetBorderColor(theme.FocusColor)
	} else {
		t.SetBorderColor(theme.BorderColor)
	}
	t.Box.DrawForSubclass(screen, t)
	x, y, w, h, vw, vh := t.dimensions()
	theme.ClearRect(screen, x, y, w, h, theme.BaseStyle)
	if w < 10 || h < 3 {
		return
	}
	t.clamp()
	r := t.result
	if r == nil {
		theme.PutClip(screen, "Run a query to see results", x+1, y+1, x, x+w, theme.BaseStyle)
		return
	}
	if len(r.Columns) == 0 {
		theme.PutClip(screen, fmt.Sprintf("Statement completed · %d rows affected", r.Affected), x+1, y+1, x, x+w, theme.BaseStyle)
		return
	}
	theme.ClearRect(screen, x, y, w, 1, theme.HeaderStyle)
	theme.PutClip(screen, "#", x+1, y, x, x+6, theme.HeaderStyle)
	first := sort.Search(len(r.Columns), func(c int) bool { return r.Offsets[c+1] > t.left })
	for c := first; c < len(r.Columns) && r.Offsets[c]-t.left < vw; c++ {
		cx := x + 7 + r.Offsets[c] - t.left
		right := min(x+7+vw, cx+r.Widths[c]-1)
		theme.PutClip(screen, r.Columns[c], cx+1, y, x+7, right, theme.HeaderStyle)
		for vr := 0; vr < vh && t.top+vr < len(r.Rows); vr++ {
			rowIndex := t.top + vr
			style := theme.BaseStyle
			if rowIndex%2 == 1 {
				style = style.Background(tcell.NewHexColor(0x182131))
			}
			style = editStyle(style, t.rowMarks[rowIndex])
			if t.HasFocus() && rowIndex == t.row && c == t.col {
				style = theme.SelectedStyle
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
				theme.PutClip(screen, cell.Text, cx+1, y+1+vr, x+7, right, style)
			}
			separator := cx + r.Widths[c] - 1
			if separator >= x+7 && separator < x+7+vw {
				screen.SetContent(separator, y+1+vr, '│', nil, theme.BaseStyle.Foreground(theme.BorderColor))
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
		theme.PutClip(screen, label, x, y+1+vr, x, x+6, theme.BaseStyle.Foreground(tcell.NewHexColor(0x718096)))
	}
	total := r.Offsets[len(r.Columns)]
	scrollStyle := theme.BaseStyle.Foreground(theme.BorderColor)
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
func (t *virtualTable) ensureSelected() {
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
func (t *virtualTable) copyCell() {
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
