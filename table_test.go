package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func simulation(t testing.TB, w, h int) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(w, h)
	t.Cleanup(s.Fini)
	return s
}
func lineText(s tcell.Screen, y, width int) string {
	var text strings.Builder
	for x := 0; x < width; x++ {
		ch, _, _, _ := s.GetContent(x, y)
		text.WriteRune(ch)
	}
	return text.String()
}
func wideResult(rows, cols int) *Result {
	r := &Result{Columns: make([]string, cols), Rows: make([][]Cell, rows), Widths: make([]int, cols), Offsets: make([]int, cols+1)}
	row := make([]Cell, cols)
	for c := range row {
		r.Columns[c] = fmt.Sprintf("column_%04d", c)
		row[c] = Cell{Text: fmt.Sprintf("value_%04d", c)}
		r.Widths[c] = 25
		r.Offsets[c+1] = r.Offsets[c] + 25
	}
	for i := range r.Rows {
		r.Rows[i] = row
	}
	return r
}
func TestTableHorizontalVirtualizationAndMouse(t *testing.T) {
	screen := simulation(t, 100, 24)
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
	screen := simulation(t, 80, 20)
	table := newTable()
	table.SetRect(0, 0, 80, 20)
	r := &Result{Columns: []string{"text", "null"}, Rows: [][]Cell{{{Text: "café 雪"}, {Text: "NULL", Null: true}}}}
	r.prepare()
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
			screen := simulation(b, 160, 45)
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
