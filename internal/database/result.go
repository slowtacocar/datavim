package database

import (
	"fmt"
	"strings"
	"time"

	"github.com/rivo/uniseg"
)

type Cell struct {
	Text    string
	RawText string // Original value when display escaping changes it; retained for clipboard copying.
	Null    bool
}
type Result struct {
	Columns         []string
	Rows            [][]Cell
	Widths, Offsets []int
	Elapsed         time.Duration
	Truncated       bool
	Affected        int64
	RowOffset       int
}

var CellEscaper = strings.NewReplacer("\r", "\\r", "\n", "\\n", "\t", "\\t", "\x1b", "\\x1b")

func FormatCell(value any) Cell {
	if value == nil {
		return Cell{Text: "NULL", Null: true}
	}
	switch v := value.(type) {
	case []byte:
		if v == nil {
			return Cell{Text: "NULL", Null: true}
		}
		return formatTextCell(string(v))
	case time.Time:
		return Cell{Text: v.Format(time.RFC3339Nano)}
	default:
		return formatTextCell(fmt.Sprint(v))
	}
}

func formatTextCell(raw string) Cell {
	cell := Cell{Text: CellEscaper.Replace(raw)}
	if cell.Text != raw {
		cell.RawText = raw
	}
	return cell
}
func BoundedWidth(text string) int {
	g := uniseg.NewGraphemes(text)
	n := 0
	for n < 64 && g.Next() {
		n += g.Width()
	}
	return min(n, 64)
}
func (r *Result) Prepare() {
	r.Widths = make([]int, len(r.Columns))
	r.Offsets = make([]int, len(r.Columns)+1)
	for c, name := range r.Columns {
		w := max(4, BoundedWidth(name))
		for _, row := range r.Rows {
			if c < len(row) {
				w = max(w, BoundedWidth(row[c].Text))
			}
			if w >= 64 {
				break
			}
		}
		r.Widths[c] = w + 3
		r.Offsets[c+1] = r.Offsets[c] + r.Widths[c]
	}
}
