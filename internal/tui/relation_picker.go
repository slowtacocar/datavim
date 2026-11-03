package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"datavim/internal/database"
)

type relationChoice struct {
	Table         database.TableName
	Filter, Label string
	Columns       []string
}

func quoteCell(value database.Cell, driver string) (string, error) {
	if value.Null {
		return "", fmt.Errorf("NULL does not identify a related row")
	}
	raw := value.Text
	if value.RawText != "" {
		raw = value.RawText
	}
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("cannot navigate a key containing a NUL byte")
	}
	if driver == "postgres" || driver == "postgresql" {
		return "E'" + strings.ReplaceAll(strings.ReplaceAll(raw, `\`, `\\`), `'`, `''`) + "'", nil
	}
	if driver == "snowflake" {
		raw = strings.ReplaceAll(raw, `\`, `\\`)
	}
	return "'" + strings.ReplaceAll(raw, `'`, `''`) + "'", nil
}
func relationChoices(table database.TableName, column string, columns []string, row []database.Cell, fks []database.ForeignKey, driver string) ([]relationChoice, error) {
	indices := map[string]int{}
	for i, c := range columns {
		indices[c] = i
	}
	var choices []relationChoice
	var valueErr error
	seen := map[string]bool{}
	for _, fk := range fks {
		for _, incoming := range []bool{true, false} {
			current, destination := fk.Source, fk.Target
			if incoming {
				current, destination = fk.Target, fk.Source
			}
			if !database.SameTable(current, table, driver) {
				continue
			}
			relevant := false
			for _, pair := range fk.Columns {
				source := pair.Source
				if incoming {
					source = pair.Target
				}
				if source == column {
					relevant = true
				}
			}
			if !relevant {
				continue
			}
			var predicates []string
			var targets []string
			for _, pair := range fk.Columns {
				source, target := pair.Source, pair.Target
				if incoming {
					source, target = pair.Target, pair.Source
				}
				i, ok := indices[source]
				if !ok || i >= len(row) {
					valueErr = fmt.Errorf("foreign key %s needs column %s in the current row", fk.Name, source)
					predicates = nil
					break
				}
				literal, err := quoteCell(row[i], driver)
				if err != nil {
					valueErr = err
					predicates = nil
					break
				}
				predicates = append(predicates, database.QuoteIdentifier(target)+" = "+literal)
				targets = append(targets, target)
			}
			if len(predicates) == 0 {
				continue
			}
			filter := "WHERE " + strings.Join(predicates, " AND ")
			label := destination.Label(driver)
			key := database.RelationTableKey(destination) + "\x00" + filter
			if !seen[key] {
				choices = append(choices, relationChoice{Table: destination, Filter: filter, Label: label, Columns: targets})
				seen[key] = true
			}
		}
	}

	counts := map[string]int{}
	for _, choice := range choices {
		counts[choice.Label]++
	}
	for i := range choices {
		if counts[choices[i].Label] > 1 {
			choices[i].Label += " (" + strings.Join(choices[i].Columns, ", ") + ")"
		}
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].Label < choices[j].Label })
	return choices, valueErr
}

type relationPicker struct {
	connection, key, driver, column string
	table                           database.TableName
	columns                         []string
	row                             []database.Cell
	list                            *tview.List
	status                          *tview.TextView
	choices                         []relationChoice
	snapshot                        database.CatalogSnapshot
	updated                         bool
	panel                           *tview.Flex
	screen                          tcell.Screen
	anchorX, anchorY                int
}

func (p *relationPicker) update(s database.CatalogSnapshot) {
	if p.updated && s.Revision < p.snapshot.Revision {
		return
	}
	p.snapshot = s
	p.updated = true
	choices, err := relationChoices(p.table, p.column, p.columns, p.row, s.ForeignKeys, p.driver)
	var previous relationChoice
	if i := p.list.GetCurrentItem(); i >= 0 && i < len(p.choices) {
		previous = p.choices[i]
	}
	p.choices = choices
	p.list.Clear()
	for i, choice := range choices {
		p.list.AddItem(tview.Escape(choice.Label), "", 0, nil)
		if choice.Label == previous.Label && choice.Filter == previous.Filter {
			p.list.SetCurrentItem(i)
		}
	}
	message := ""
	if len(choices) == 0 {
		message = " No declared foreign keys for " + p.column + " in enabled schemas"
		if err != nil {
			message = err.Error()
		}
	}
	if s.Loading {
		if message != "" {
			message += "\n"
		}
		message += "Refreshing…"
	}
	if s.Err != "" {
		message += "\n Metadata refresh failed: " + s.Err
	}
	if s.RelationError != "" {
		message += "\n Foreign-key metadata unavailable: " + s.RelationError
	}
	if s.Auth.Waiting {
		message = " AWS sign-in · F3 copies URL · F4 cancels\n Code: " + s.Auth.Code + "\n " + s.Auth.URL
	}
	p.status.SetText(strings.TrimSpace(message))
	p.resize()
}
func (p *relationPicker) resize() {
	if p.panel == nil || p.screen == nil {
		return
	}
	sw, sh := p.screen.Size()
	width := 18
	for _, choice := range p.choices {
		width = max(width, database.BoundedWidth(choice.Label)+4)
	}
	statusRows := 0
	if p.status.GetText(false) != "" {
		statusRows = 1
		if p.snapshot.Err != "" || p.snapshot.RelationError != "" {
			statusRows = 3
			width = max(width, 60)
		}
		if len(p.choices) == 0 {
			width = max(width, 46)
			statusRows = max(statusRows, 2)
		}
		if p.snapshot.Auth.Waiting {
			statusRows = 4
			width = max(width, 64)
		}
	}
	width = min(width, max(1, sw-2))
	rows := min(12, len(p.choices))
	if rows == 0 && statusRows == 0 {
		statusRows = 1
	}
	height := min(rows+statusRows+2, max(1, sh-2))
	p.panel.ResizeItem(p.status, statusRows, 0)
	x := min(max(0, p.anchorX), max(0, sw-width))
	y := p.anchorY
	if y+height > sh {
		y = p.anchorY - height - 1
	}
	y = min(max(0, y), max(0, sh-height))
	p.panel.SetRect(x, y, width, height)
}

func (u *Workbench) showRelations() {
	tab := u.workspaceTab
	if !tab.isTable() {
		tab.status.SetText(" Shift+Enter follows foreign keys in table tabs · Ctrl+Space opens a table")
		return
	}
	if tab.busy {
		tab.status.SetText(" Wait for this table's current operation before following a foreign key")
		return
	}
	r := tab.table.result
	row, col := tab.table.row, tab.table.col
	if r == nil || row < 0 || row >= len(r.Rows) || col < 0 || col >= len(r.Columns) {
		return
	}
	profile := u.config.Connections[tab.name]
	p := &relationPicker{connection: tab.name, driver: profile.Str("driver"), table: *tab.saved.Table, column: r.Columns[col], columns: append([]string(nil), r.Columns...), row: append([]database.Cell(nil), r.Rows[row]...), list: tview.NewList().ShowSecondaryText(false), status: tview.NewTextView().SetWrap(true).SetWordWrap(false)}
	p.status.SetText("Loading relationships…")
	p.screen = u.screen
	choose := func() {
		i := p.list.GetCurrentItem()
		if u.relationPicker != p || i < 0 || i >= len(p.choices) {
			return
		}
		choice := p.choices[i]
		u.closeDialog()
		u.openTableTab(p.connection, choice.Table, &choice.Filter)
	}
	p.list.SetSelectedFunc(func(int, string, string, rune) { choose() })
	panel := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(p.list, 0, 1, true).AddItem(p.status, 1, 0, false)
	panel.SetBorder(true).SetTitle(" Related rows ")
	p.panel = panel
	panel.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		switch e.Key() {
		case tcell.KeyEnter:
			choose()
			return nil
		case tcell.KeyCtrlR:
			u.ensureCatalog(p.connection, true)
			return nil
		}
		return e
	})
	x, y, _, _, _, _ := tab.table.dimensions()
	p.anchorX = x + 7 + max(0, r.Offsets[col]-tab.table.left)
	p.anchorY = y + 2 + max(0, row-tab.table.top)
	p.resize()
	u.closeDialog()
	u.modal = true
	u.relationPicker = p
	u.pages.AddPage("dialog", panel, false, true)
	u.app.SetFocus(p.list)
	u.ensureCatalog(p.connection, false)
}
func (u *Workbench) closeRelationPicker() {
	if p := u.relationPicker; p != nil && p.snapshot.Auth.Waiting {
		u.catalogs.Cancel(p.key)
	}
	u.relationPicker = nil
}
