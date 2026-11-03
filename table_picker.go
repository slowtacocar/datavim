package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type tableCandidate struct {
	table              TableName
	connection, driver string
	label              string
	name, qualified    []rune
}
type tableMatch struct {
	index int
	score int
}

// Match subsequences with bonuses for consecutive characters and word starts.
// Names are normalized once when metadata arrives, keeping typing inexpensive.
func fuzzyTableScore(query, target []rune) (int, bool) {
	if len(query) == 0 {
		return 0, true
	}
	score, pos, previous := 0, 0, -2
	for _, ch := range query {
		found := -1
		for pos < len(target) {
			if target[pos] == ch {
				found = pos
				pos++
				break
			}
			pos++
		}
		if found < 0 {
			return 0, false
		}
		score += 10
		if found == previous+1 {
			score += 12
		}
		if found == 0 || !unicode.IsLetter(target[found-1]) && !unicode.IsDigit(target[found-1]) {
			score += 16
		}
		if previous >= 0 {
			score -= min(6, found-previous-1)
		} else {
			score -= min(12, found)
		}
		previous = found
	}
	return score - len(target)/4, true
}
func matchTables(query string, candidates []tableCandidate) []tableMatch {
	q := []rune(strings.ToLower(strings.Join(strings.Fields(query), "")))
	matches := make([]tableMatch, 0, len(candidates))
	emptyRanks := map[string]int{}
	for index, candidate := range candidates {
		score, ok := fuzzyTableScore(q, candidate.qualified)
		if len(q) == 0 {
			score = -emptyRanks[candidate.connection]
			emptyRanks[candidate.connection]++
		}
		if len(q) > 0 {
			if nameScore, nameOK := fuzzyTableScore(q, candidate.name); nameOK {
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
	profile           Profile
	snapshot          CatalogSnapshot
	updated           bool
}
type TablePicker struct {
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
	names := u.config.names()
	if len(names) == 0 {
		u.status.SetText(" Add a connection with F2 before searching tables")
		return
	}
	p := &TablePicker{connections: map[string]*pickerConnection{}, names: names, input: tview.NewInputField().SetLabel(" Search: "), list: tview.NewList().ShowSecondaryText(false).SetSelectedFocusOnly(false), info: tview.NewTextView(), status: tview.NewTextView().SetWrap(true).SetWordWrap(false)}
	for _, name := range names {
		profile := u.config.Connections[name]
		p.connections[name] = &pickerConnection{name: name, driver: profile.str("driver"), profile: profile}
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
func (p *TablePicker) selectedTable() (TableName, bool) {
	if p.list.GetItemCount() == 0 {
		return TableName{}, false
	}
	return p.candidates[p.matches[p.list.GetCurrentItem()].index].table, true
}
func (p *TablePicker) filter(query string) {
	p.matches = matchTables(query, p.candidates)
	p.list.Clear()
	for _, m := range p.matches[:min(200, len(p.matches))] {
		candidate := p.candidates[m.index]
		p.list.AddItem(tview.Escape(candidate.label+" · "+candidate.table.Kind), "", 0, nil)
	}
	p.updateInfo()
}
func (p *TablePicker) updateInfo() {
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
func (p *TablePicker) selectedCandidate() (tableCandidate, bool) {
	if p.list.GetItemCount() == 0 {
		return tableCandidate{}, false
	}
	return p.candidates[p.matches[p.list.GetCurrentItem()].index], true
}
func (p *TablePicker) update(name string, s CatalogSnapshot) {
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
func (p *TablePicker) rebuild() {
	selected, hadSelection := p.selectedCandidate()
	p.candidates = nil
	for _, name := range p.names {
		c := p.connections[name]
		for _, table := range c.snapshot.Tables {
			if !c.profile.schemaEnabled(table.Schema) {
				continue
			}
			label := name + " │ " + table.label(c.driver)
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
func (p *TablePicker) authConnection() *pickerConnection {
	for _, name := range p.names {
		if c := p.connections[name]; c.snapshot.Auth.Waiting {
			return c
		}
	}
	return nil
}
func (p *TablePicker) updateStatus() {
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
func (u *Workbench) cancelPickerRefreshes(p *TablePicker, authOnly bool) {
	for _, c := range p.connections {
		if !authOnly || c.snapshot.Auth.Waiting {
			u.catalogs.Cancel(c.key)
		}
	}
}
func (u *Workbench) openPickedTable(p *TablePicker) {
	i := p.list.GetCurrentItem()
	if u.tablePicker != p || i < 0 || i >= p.list.GetItemCount() {
		return
	}
	candidate := p.candidates[p.matches[i].index]
	u.closeDialog()
	u.openTableTab(candidate.connection, candidate.table, nil)
}
func (u *Workbench) ensureCatalog(name string, force bool) {
	profile, ok := u.config.Connections[name]
	if !ok {
		return
	}
	copy := Profile{}
	for k, v := range profile {
		copy[k] = v
	}
	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		resolved, key, err := catalogProfile(copy)
		if err != nil {
			u.post(func() {
				if request := u.pendingEdit; request != nil && request.tab.name == name {
					u.closeDialog()
					request.tab.status.SetText("Metadata unavailable: " + err.Error())
				}
				if f := u.relationPicker; f != nil && f.connection == name {
					f.status.SetText("Metadata error: " + err.Error() + " · Ctrl+R retries")
				}
				if p := u.tablePicker; p != nil {
					if c := p.connections[name]; c != nil {
						c.snapshot.Err = err.Error()
						p.updateInfo()
						p.updateStatus()
					}
				}
			})
			return
		}
		u.post(func() {
			if u.catalogKeys[name] != key {
				delete(u.catalogByName, name)
			}
			u.catalogKeys[name] = key
			if request := u.pendingEdit; request != nil && request.tab.name == name {
				request.key = key
			}
			if f := u.relationPicker; f != nil && f.connection == name {
				f.key = key
			}
			if p := u.tablePicker; p != nil {
				if c := p.connections[name]; c != nil {
					if c.key != "" && c.key != key {
						c.updated = false
						c.snapshot = CatalogSnapshot{}
					}
					c.key = key
				}
			}
		})
		u.catalogs.Refresh(u.ctx, key, resolved, force, func(snapshot CatalogSnapshot) {
			u.post(func() {
				u.storeCatalogSnapshot(key, snapshot)
				if f := u.relationPicker; f != nil && f.key == key {
					f.update(snapshot)
				}
				if p := u.tablePicker; p != nil {
					for _, name := range p.names {
						if p.connections[name].key == key {
							p.update(name, snapshot)
						}
					}
				}
			})
		})
	}()
}
func (u *Workbench) catalogLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-ticker.C:
			u.post(func() {
				for _, name := range u.config.names() {
					u.ensureCatalog(name, false)
				}
			})
		}
	}
}
func defaultCatalogCache() *CatalogCache {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return newCatalogCache(filepath.Join(dir, "datavim", "catalog"))
}
