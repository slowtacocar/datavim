package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
	"datavim/internal/testutil"
)

func lineText(s tcell.Screen, y, width int) string {
	var text strings.Builder
	for x := 0; x < width; x++ {
		ch, _, _, _ := s.GetContent(x, y)
		text.WriteRune(ch)
	}
	return text.String()
}
func wideResult(rows, cols int) *database.Result {
	r := &database.Result{Columns: make([]string, cols), Rows: make([][]database.Cell, rows), Widths: make([]int, cols), Offsets: make([]int, cols+1)}
	row := make([]database.Cell, cols)
	for c := range row {
		r.Columns[c] = fmt.Sprintf("column_%04d", c)
		row[c] = database.Cell{Text: fmt.Sprintf("value_%04d", c)}
		r.Widths[c] = 25
		r.Offsets[c+1] = r.Offsets[c] + 25
	}
	for i := range r.Rows {
		r.Rows[i] = row
	}
	return r
}
func TestTableHorizontalVirtualizationAndMouse(t *testing.T) {
	screen := testutil.Simulation(t, 100, 24)
	table := newTable()
	table.SetRect(0, 0, 100, 24)
	r := wideResult(10000, 2000)
	table.SetResult(r)
	table.left = r.Offsets[1700]
	table.top = 8000
	table.Draw(screen)
	if got := lineText(screen, 1, 100); !strings.Contains(got, "column_1700") || strings.Contains(got, "column_0000") {
		t.Fatalf("wrong viewport header: %q", got)
	}
	if got := lineText(screen, 2, 100); !strings.Contains(got, "value_1700") || !strings.Contains(got, "8001") {
		t.Fatalf("wrong viewport row: %q", got)
	}
	handler := table.MouseHandler()
	handler(tview.MouseScrollDown, tcell.NewEventMouse(20, 10, tcell.WheelDown, tcell.ModNone), func(tview.Primitive) {})
	if table.top != 8001 {
		t.Fatalf("wheel scrolled to %d", table.top)
	}
	handler(tview.MouseScrollUp, tcell.NewEventMouse(20, 10, tcell.WheelUp, tcell.ModNone), func(tview.Primitive) {})
	if table.top != 8000 {
		t.Fatalf("wheel scrolled up to %d", table.top)
	}
	handler(tview.MouseScrollRight, tcell.NewEventMouse(20, 10, tcell.WheelRight, tcell.ModNone), func(tview.Primitive) {})
	if table.left != r.Offsets[1700]+6 {
		t.Fatalf("horizontal wheel offset %d", table.left)
	}
	handler(tview.MouseLeftDown, tcell.NewEventMouse(98, 20, tcell.Button1, tcell.ModNone), func(tview.Primitive) {})
	handler(tview.MouseLeftUp, tcell.NewEventMouse(98, 20, tcell.ButtonNone, tcell.ModNone), func(tview.Primitive) {})
	if table.top < 9000 {
		t.Fatalf("scrollbar did not move viewport: %d", table.top)
	}
}
func TestTableUnicodeAndNull(t *testing.T) {
	screen := testutil.Simulation(t, 80, 20)
	table := newTable()
	table.SetRect(0, 0, 80, 20)
	r := &database.Result{Columns: []string{"text", "null"}, Rows: [][]database.Cell{{{Text: "café 雪"}, {Text: "NULL", Null: true}}}}
	r.Prepare()
	table.SetResult(r)
	table.Draw(screen)
	if !strings.Contains(lineText(screen, 2, 80), "café 雪") {
		t.Fatal("Unicode text not drawn")
	}
	if !strings.Contains(lineText(screen, 2, 80), "NULL") {
		t.Fatal("NULL not drawn")
	}
}
func BenchmarkTableScroll(b *testing.B) {
	for _, columns := range []int{20, 200, 2000} {
		b.Run(fmt.Sprintf("columns=%d", columns), func(b *testing.B) {
			screen := testutil.Simulation(b, 160, 45)
			table := newTable()
			table.SetRect(0, 0, 160, 45)
			r := wideResult(10000, columns)
			table.SetResult(r)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				table.top = i % 9000
				table.left = (i % max(1, columns-10)) * 25
				table.Draw(screen)
			}
		})
	}
}
