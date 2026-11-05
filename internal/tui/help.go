package tui

import "github.com/rivo/tview"

func (u *Workbench) shortcutHints(width int) string {
	if u.modal {
		return " Esc Close popup · Tab Next control"
	}
	if u.workspaceTab != nil && u.table.HasFocus() {
		if u.isTable() {
			if width < 125 {
				return " F1 Help · Enter Edit · Paste · a Add row · Del Delete · F6 Apply · F7 Discard · ^K Editor"
			}
			return " F1 Help · Enter Edit · Paste Replace · a/Ins Add row · Del Delete · y Copy · F6 Apply · F7 Discard · ^F Columns · ^K Editor"
		}
		return " F1 Help · Arrows Move · y/^C Copy · ^F Columns · [/] Pages · ^K Editor · ^Space Tables"
	}
	return " F1 Help · ^Enter/F5 Run · ^J Results · ^Space Tables · F2 Connect · ^T New · ^[ / ^] Tabs · ^Q Quit"
}

func (u *Workbench) showHelp() {
	focus := u.app.GetFocus()
	text := tview.NewTextView().SetScrollable(true).SetWrap(true).SetText(`TABLE RESULTS
  a / Insert       Add a blank row in the table
  Enter            Edit the selected cell; Ctrl+Enter stages its value
  Terminal paste   Replace the selected cell directly (staged)
  Delete           Mark a row for deletion; repeat to undo
                   Deleting a new row cancels its insertion
  F6 / Apply       Commit this tab's pending edits in one transaction
  F7 / Discard     Discard this tab's pending edits
  Shift+Enter      Follow foreign keys to related rows

ALL RESULTS
  Arrow keys       Select a cell
  PageUp/PageDown  Move through the current page
  [ / ]            Previous / next result page
  Ctrl+F           Fuzzy search columns and jump to one
  y / Ctrl+C       Copy the full selected cell through OSC 52
  Mouse wheel      Scroll; Shift+wheel scrolls horizontally
  Ctrl+K           Focus the editor

EDITOR
  Ctrl+Enter / F5  Run the buffer
  Ctrl+J           Focus results (after navigating editor splits)
  Space           Neovim leader; which-key shows editor bindings

WORKSPACE
  F1              Show this help
  Ctrl+Space      Search tables across all connections
  F2              Connections and settings
  Ctrl+T          New query tab; choose its connection
  Ctrl+[ / Ctrl+] Previous / next tab
  Ctrl+PageUp/Down Previous / next tab aliases
  F8              Close the current tab
  F3              Copy a pending AWS sign-in URL
  F4              Cancel the current query or connection
  Ctrl+Q          Save workspace and quit
  Esc             Close a popup

Use arrows, PageUp/PageDown, or the mouse wheel to scroll this help.`)
	text.SetBorder(true).SetTitle(" Shortcuts · Esc closes ")
	text.ScrollToBeginning()
	u.dialog(text, 90, 32)
	u.dialogReturnFocus = focus
}
