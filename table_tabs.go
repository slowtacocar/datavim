package main

import (
	"fmt"
	"strings"
)

type tableOpenRequest struct{ filter string }

func (t *WorkspaceTab) isTable() bool { return t.saved.Kind == "table" && t.saved.Table != nil }
func (t *WorkspaceTab) restoreLayout() {
	if t.isTable() {
		t.layout.ResizeItem(t.editor, 7, 0).ResizeItem(t.results, 0, 1)
	} else {
		t.layout.ResizeItem(t.editor, 0, 3).ResizeItem(t.results, 0, 2)
	}
}
func sameTable(a, b TableName, driver string) bool {
	return a.Schema == b.Schema && a.Name == b.Name && (driver != "snowflake" || a.Database == b.Database)
}
func tableQuery(table TableName, driver, filter string) (string, error) {
	filter = strings.TrimSpace(filter)
	words := sqlTopLevelWords(filter)
	if len(words) > 0 {
		if words[0] != "WHERE" && !(len(words) > 1 && words[0] == "ORDER" && words[1] == "BY") {
			return "", fmt.Errorf("table tabs accept only WHERE and ORDER BY clauses; use a query tab for full SQL")
		}
		for _, word := range words {
			switch word {
			case "SELECT", "FROM", "JOIN", "UNION", "INTERSECT", "EXCEPT", "GROUP", "HAVING", "LIMIT", "OFFSET", "FETCH", "RETURNING", "FOR", "INTO", "WINDOW":
				return "", fmt.Errorf("%s belongs in a query tab; table tabs accept WHERE and ORDER BY", word)
			}
		}
	}
	base := strings.TrimSuffix(table.SelectSQL(driver), ";")
	query := base + "\n" + filter
	if postgresStatementCount(query, true) != 1 {
		return "", fmt.Errorf("a table tab can run only one SELECT; use a query tab for other SQL")
	}
	// A newline keeps a trailing line comment from swallowing appended SQL.
	return query + "\n", nil
}
func (u *Workbench) openTableTab(connection string, table TableName, filter *string) *WorkspaceTab {
	profile, ok := u.config.Connections[connection]
	if !ok {
		u.status.SetText(" Connection no longer exists: " + connection)
		return nil
	}
	for _, tab := range u.tabs {
		if tab.isTable() && tab.name == connection && sameTable(*tab.saved.Table, table, profile.str("driver")) {
			u.activateTab(tab)
			if filter == nil && tab.table.result == nil && !tab.busy {
				u.captureTab(tab)
				text := strings.Join(tab.saved.Buffer.Lines, "\n")
				filter = &text
			}
			if filter != nil {
				tab.pendingTable = &tableOpenRequest{filter: *filter}
				if tab.busy && tab.queryCancel != nil {
					tab.queryCancel()
				}
				u.applyPendingTableOpen(tab)
			}
			return tab
		}
	}
	text := ""
	if filter != nil {
		text = *filter
	}
	tab := u.createTab(SavedTab{Kind: "table", Table: &table, Connection: connection, Buffer: BufferSnapshot{Lines: strings.Split(text, "\n"), Cursor: [2]int{1, 0}, Modified: text != ""}})
	u.activateTab(tab)
	query, err := tableQuery(table, profile.str("driver"), text)
	if err != nil {
		tab.showError(err.Error())
		return tab
	}
	tab.focusResults = true
	u.connectTab(tab, connection, query)
	return tab
}
func (u *Workbench) applyPendingTableOpen(tab *WorkspaceTab) {
	if tab.closed || tab.busy || tab.pendingTable == nil || !tab.editor.Ready() {
		return
	}
	request := tab.pendingTable
	tab.pendingTable = nil
	if u.guardEdits(tab, func() { tab.pendingTable = request; u.applyPendingTableOpen(tab) }) {
		return
	}
	var snapshot BufferSnapshot
	err := tab.editor.Client().ExecLua(`local text=...; vim.api.nvim_buf_set_lines(0,0,-1,false,vim.split(text,"\n",{plain=true})); vim.api.nvim_win_set_cursor(0,{1,0}); vim.bo.modified=true; vim.g.datavim_snapshot_revision=(vim.g.datavim_snapshot_revision or 0)+1; return {lines=vim.api.nvim_buf_get_lines(0,0,-1,false),filename=vim.api.nvim_buf_get_name(0),cursor={1,0},modified=true,revision=vim.g.datavim_snapshot_revision}`, &snapshot, request.filter)
	if err != nil {
		tab.showError(err.Error())
		return
	}
	tab.setBuffer(snapshot)
	u.queueWorkspaceSave()
	profile := u.config.Connections[tab.name]
	query, err := tableQuery(*tab.saved.Table, profile.str("driver"), request.filter)
	if err != nil {
		tab.showError(err.Error())
		return
	}
	tab.focusResults = true
	if tab.db == nil {
		u.connectTab(tab, tab.name, query)
	} else {
		u.executeTabQuery(tab, query)
	}
}

func tableTabIdentity(connection string, table TableName, driver string) string {
	database := ""
	if driver == "snowflake" {
		database = table.Database
	}
	return connection + "\x00" + database + "\x00" + table.Schema + "\x00" + table.Name
}
