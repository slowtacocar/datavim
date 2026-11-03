package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
)

type columnMatch struct{ index, score int }
type columnPicker struct {
	tab     *workspaceTab
	result  *database.Result
	input   *tview.InputField
	list    *tview.List
	info    *tview.TextView
	matches []columnMatch
	folded  [][]rune
}

func (p *columnPicker) filter(text string) {
	query := []rune(strings.ToLower(strings.Join(strings.Fields(text), "")))
	p.matches = nil
	for i, target := range p.folded {
		if score, ok := fuzzyScore(query, target); ok {
			p.matches = append(p.matches, columnMatch{i, score})
		}
	}
	sort.Slice(p.matches, func(i, j int) bool {
		if p.matches[i].score != p.matches[j].score {
			return p.matches[i].score > p.matches[j].score
		}
		return p.matches[i].index < p.matches[j].index
	})
	p.list.Clear()
	counts := map[string]int{}
	for _, name := range p.result.Columns {
		counts[name]++
	}
	for i, m := range p.matches {
		label := p.result.Columns[m.index]
		if counts[label] > 1 {
			label += fmt.Sprintf(" (column %d)", m.index+1)
		}
		p.list.AddItem(tview.Escape(label), "", 0, nil)
		if len(query) == 0 && m.index == p.tab.table.col {
			p.list.SetCurrentItem(i)
		}
	}
	p.info.SetText(fmt.Sprintf(" %d / %d columns", len(p.matches), len(p.result.Columns)))
}
func (u *Workbench) showColumnPicker() {
	tab := u.workspaceTab
	r := tab.table.result
	if u.modal {
		return
	}
	if r == nil || len(r.Columns) == 0 {
		tab.status.SetText(" Run a query before searching result columns")
		return
	}
	p := &columnPicker{tab: tab, result: r, input: tview.NewInputField().SetLabel(" Search: "), list: tview.NewList().ShowSecondaryText(false).SetSelectedFocusOnly(false), info: tview.NewTextView()}
	width := 32
	for _, name := range r.Columns {
		p.folded = append(p.folded, []rune(strings.ToLower(name)))
		width = max(width, database.BoundedWidth(name)+4)
	}
	p.input.SetChangedFunc(p.filter)
	choose := func() {
		i := p.list.GetCurrentItem()
		if u.columnPicker != p || i < 0 || i >= len(p.matches) {
			return
		}
		if tab.closed || tab != u.workspaceTab || tab.table.result != p.result {
			u.closeDialog()
			return
		}
		index := p.matches[i].index
		u.closeDialog()
		tab.table.selectColumn(index)
		u.app.SetFocus(tab.table)
	}
	p.list.SetSelectedFunc(func(int, string, string, rune) { choose() })
	panel := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(p.input, 1, 0, true).AddItem(p.info, 1, 0, false).AddItem(p.list, 0, 1, false)
	panel.SetBorder(true).SetTitle(" Find column ")
	panel.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		delta := 0
		switch e.Key() {
		case tcell.KeyEnter:
			choose()
			return nil
		case tcell.KeyUp, tcell.KeyCtrlP:
			delta = -1
		case tcell.KeyDown, tcell.KeyCtrlN:
			delta = 1
		case tcell.KeyPgUp:
			delta = -10
		case tcell.KeyPgDn:
			delta = 10
		case tcell.KeyTab:
			u.app.SetFocus(p.input)
			return nil
		}
		if delta != 0 {
			if n := p.list.GetItemCount(); n > 0 {
				p.list.SetCurrentItem(min(n-1, max(0, p.list.GetCurrentItem()+delta)))
			}
			return nil
		}
		return e
	})
	p.filter("")
	u.dialog(panel, min(72, width), min(18, len(r.Columns)+4))
	u.columnPicker = p
}
func (t *virtualTable) selectColumn(index int) {
	if t.result == nil || index < 0 || index >= len(t.result.Columns) {
		return
	}
	t.col = index
	_, _, _, _, vw, _ := t.dimensions()
	start, end := t.result.Offsets[index], t.result.Offsets[index+1]
	if end-start > vw || start < t.left {
		t.left = start
	} else if end > t.left+vw {
		t.left = end - vw
	}
	t.clamp()
}
