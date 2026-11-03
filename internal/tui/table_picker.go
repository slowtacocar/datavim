package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
)

type tableCandidate struct {
	table              database.TableName
	connection, driver string
	label              string
	name, qualified    []rune
}
type tableMatch struct {
	index int
	score int
}

func matchTables(query string, candidates []tableCandidate) []tableMatch {
	q := []rune(strings.ToLower(strings.Join(strings.Fields(query), "")))
	matches := make([]tableMatch, 0, len(candidates))
	emptyRanks := map[string]int{}
	for index, candidate := range candidates {
		score, ok := fuzzyScore(q, candidate.qualified)
		if len(q) == 0 {
			score = -emptyRanks[candidate.connection]
			emptyRanks[candidate.connection]++
		}
		if len(q) > 0 {
			if nameScore, nameOK := fuzzyScore(q, candidate.name); nameOK {
				score = nameScore + 10000
				ok = true
			}
		}
		if ok {
			matches = append(matches, tableMatch{index, score})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return candidates[matches[i].index].label < candidates[matches[j].index].label
	})
	return matches
}

type pickerConnection struct {
	name, key, driver string
	profile           appconfig.Profile
	snapshot          database.CatalogSnapshot
	updated           bool
}
type tablePicker struct {
	connections  map[string]*pickerConnection
	names        []string
	input        *tview.InputField
	list         *tview.List
	info, status *tview.TextView
	candidates   []tableCandidate
	matches      []tableMatch
}

func (u *Workbench) showTablePicker() {
	if u.modal {
		return
	}
	names := u.config.Names()
	if len(names) == 0 {
		u.status.SetText(" Add a connection with F2 before searching tables")
		return
	}
	p := &tablePicker{connections: map[string]*pickerConnection{}, names: names, input: tview.NewInputField().SetLabel(" Search: "), list: tview.NewList().ShowSecondaryText(false).SetSelectedFocusOnly(false), info: tview.NewTextView(), status: tview.NewTextView().SetWrap(true).SetWordWrap(false)}
	for _, name := range names {
		profile := u.config.Connections[name]
		p.connections[name] = &pickerConnection{name: name, driver: profile.Str("driver"), profile: profile}
	}
	p.info.SetText(" Loading cached table names…")
	p.status.SetText(" Enter opens table tab · ↑/↓ choose · Ctrl+R refresh · Esc close")
	p.input.SetChangedFunc(func(query string) { p.filter(query) })
	p.list.SetSelectedFunc(func(int, string, string, rune) { u.openPickedTable(p) })
	panel := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(p.input, 1, 0, true).AddItem(p.info, 1, 0, false).AddItem(p.list, 0, 1, false).AddItem(p.status, 4, 0, false)
	panel.SetBorder(true).SetTitle(" Tables · all connections ")
	panel.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		delta := 0
		switch e.Key() {
		case tcell.KeyEnter:
			u.openPickedTable(p)
			return nil
		case tcell.KeyDown, tcell.KeyCtrlN:
			delta = 1
		case tcell.KeyUp, tcell.KeyCtrlP:
			delta = -1
		case tcell.KeyPgDn:
			delta = 10
		case tcell.KeyPgUp:
			delta = -10
		case tcell.KeyCtrlR:
			for _, name := range p.names {
				u.ensureCatalog(name, true)
			}
			return nil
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
	u.dialog(panel, 100, 26)
	u.tablePicker = p
	for _, name := range p.names {
		u.ensureCatalog(name, false)
	}
}
func (p *tablePicker) selectedTable() (database.TableName, bool) {
	if p.list.GetItemCount() == 0 {
		return database.TableName{}, false
	}
	return p.candidates[p.matches[p.list.GetCurrentItem()].index].table, true
}
func (p *tablePicker) filter(query string) {
	p.matches = matchTables(query, p.candidates)
	p.list.Clear()
	for _, m := range p.matches[:min(200, len(p.matches))] {
		candidate := p.candidates[m.index]
		p.list.AddItem(tview.Escape(candidate.label+" · "+candidate.table.Kind), "", 0, nil)
	}
	p.updateInfo()
}
func (p *tablePicker) updateInfo() {
	loading, failed := 0, 0
	for _, c := range p.connections {
		if c.snapshot.Loading {
			loading++
		}
		if c.snapshot.Err != "" {
			failed++
		}
	}
	label := fmt.Sprintf(" %d connections · %s matches · %s tables/views", len(p.connections), formatCount(len(p.matches)), formatCount(len(p.candidates)))
	if len(p.matches) > 200 {
		label += " · showing first 200"
	}
	if loading > 0 {
		label += fmt.Sprintf(" · %d refreshing…", loading)
	}
	if failed > 0 {
		label += fmt.Sprintf(" · %d failed", failed)
	}
	p.info.SetText(label)
}
func (p *tablePicker) selectedCandidate() (tableCandidate, bool) {
	if p.list.GetItemCount() == 0 {
		return tableCandidate{}, false
	}
	return p.candidates[p.matches[p.list.GetCurrentItem()].index], true
}
func (p *tablePicker) update(name string, s database.CatalogSnapshot) {
	c := p.connections[name]
	if c == nil || c.updated && s.Revision < c.snapshot.Revision {
		return
	}
	changed := !c.updated || !s.FetchedAt.Equal(c.snapshot.FetchedAt)
	c.snapshot = s
	c.updated = true
	if changed {
		p.rebuild()
	} else {
		p.updateInfo()
	}
	p.updateStatus()
}
func (p *tablePicker) rebuild() {
	selected, hadSelection := p.selectedCandidate()
	p.candidates = nil
	for _, name := range p.names {
		c := p.connections[name]
		for _, table := range c.snapshot.Tables {
			if !c.profile.SchemaEnabled(table.Schema) {
				continue
			}
			label := name + " │ " + table.Label(c.driver)
			p.candidates = append(p.candidates, tableCandidate{table: table, connection: name, driver: c.driver, label: label, name: []rune(strings.ToLower(table.Name)), qualified: []rune(strings.ToLower(label))})
		}
	}
	p.filter(p.input.GetText())
	if hadSelection {
		for i, m := range p.matches[:p.list.GetItemCount()] {
			candidate := p.candidates[m.index]
			if candidate.table == selected.table && candidate.connection == selected.connection {
				p.list.SetCurrentItem(i)
				break
			}
		}
	}
}
func (p *tablePicker) authConnection() *pickerConnection {
	for _, name := range p.names {
		if c := p.connections[name]; c.snapshot.Auth.Waiting {
			return c
		}
	}
	return nil
}
func (p *tablePicker) updateStatus() {
	message := " Enter opens table tab · ↑/↓ choose · Ctrl+R refresh all · Esc close"
	var failures []string
	for _, name := range p.names {
		if c := p.connections[name]; c.snapshot.Err != "" {
			failures = append(failures, name+": "+c.snapshot.Err)
		}
	}
	if len(failures) > 0 {
		message = strings.Join(failures, "\n") + "\n Cached results remain searchable · Ctrl+R retries"
	}
	if c := p.authConnection(); c != nil {
		message = " AWS sign-in · " + c.name + " · F3 copies URL · F4 cancels\n Code: " + c.snapshot.Auth.Code + "\n " + c.snapshot.Auth.URL
	}
	p.status.SetText(message)
}
func (u *Workbench) cancelPickerRefreshes(p *tablePicker, authOnly bool) {
	for _, c := range p.connections {
		if !authOnly || c.snapshot.Auth.Waiting {
			u.catalogs.Cancel(c.key)
		}
	}
}
func (u *Workbench) openPickedTable(p *tablePicker) {
	i := p.list.GetCurrentItem()
	if u.tablePicker != p || i < 0 || i >= p.list.GetItemCount() {
		return
	}
	candidate := p.candidates[p.matches[i].index]
	u.closeDialog()
	u.openTableTab(candidate.connection, candidate.table, nil)
}
