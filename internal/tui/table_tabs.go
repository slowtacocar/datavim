package tui

import (
	"strings"

	"datavim/internal/database"
	"datavim/internal/workspace"
)

type tableOpenRequest struct{ filter string }

func (t *workspaceTab) isTable() bool { return t.saved.Kind == "table" && t.saved.Table != nil }
func (t *workspaceTab) restoreLayout() {
	if t.isTable() {
		t.layout.ResizeItem(t.editor, 7, 0).ResizeItem(t.results, 0, 1)
	} else {
		t.layout.ResizeItem(t.editor, 0, 3).ResizeItem(t.results, 0, 2)
	}
}

func (u *Workbench) openTableTab(connection string, table database.TableName, filter *string) *workspaceTab {
	profile, ok := u.config.Connections[connection]
	if !ok {
		u.status.SetText(" Connection no longer exists: " + connection)
		return nil
	}
	for _, tab := range u.tabs {
		if tab.isTable() && tab.name == connection && database.SameTable(*tab.saved.Table, table, profile.Str("driver")) {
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
	tab := u.createTab(workspace.SavedTab{Kind: "table", Table: &table, Connection: connection, Buffer: workspace.BufferSnapshot{Lines: strings.Split(text, "\n"), Cursor: [2]int{1, 0}, Modified: text != ""}})
	u.activateTab(tab)
	query, err := database.TableQuery(table, profile.Str("driver"), text)
	if err != nil {
		tab.showError(err.Error())
		return tab
	}
	tab.focusResults = true
	u.connectTab(tab, connection, query)
	return tab
}
func (u *Workbench) applyPendingTableOpen(tab *workspaceTab) {
	if tab.closed || tab.busy || tab.pendingTable == nil || !tab.editor.Ready() {
		return
	}
	request := tab.pendingTable
	tab.pendingTable = nil
	if u.guardEdits(tab, func() { tab.pendingTable = request; u.applyPendingTableOpen(tab) }) {
		return
	}
	var snapshot workspace.BufferSnapshot
	err := tab.editor.Client().ExecLua(`local text=...; vim.api.nvim_buf_set_lines(0,0,-1,false,vim.split(text,"\n",{plain=true})); vim.api.nvim_win_set_cursor(0,{1,0}); vim.bo.modified=true; vim.g.datavim_snapshot_revision=(vim.g.datavim_snapshot_revision or 0)+1; return {lines=vim.api.nvim_buf_get_lines(0,0,-1,false),filename=vim.api.nvim_buf_get_name(0),cursor={1,0},modified=true,revision=vim.g.datavim_snapshot_revision}`, &snapshot, request.filter)
	if err != nil {
		tab.showError(err.Error())
		return
	}
	tab.setBuffer(snapshot)
	u.queueWorkspaceSave()
	profile := u.config.Connections[tab.name]
	query, err := database.TableQuery(*tab.saved.Table, profile.Str("driver"), request.filter)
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

func tableTabIdentity(connection string, table database.TableName, driver string) string {
	database := ""
	if driver == "snowflake" {
		database = table.Database
	}
	return connection + "\x00" + database + "\x00" + table.Schema + "\x00" + table.Name
}
