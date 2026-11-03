package tui

import (
	"strconv"

	"github.com/rivo/tview"
)

func (u *Workbench) settings() {
	limit := strconv.Itoa(u.config.PageSize)
	full := u.config.NvimConfig
	form := tview.NewForm().AddInputField("Rows per page", limit, 10, tview.InputFieldInteger, func(s string) { limit = s }).AddCheckbox("Full personal Neovim config", full, func(v bool) { full = v })
	form.AddButton("Save", func() {
		n, err := strconv.Atoi(limit)
		if err != nil || n < 1 {
			form.SetTitle(" Settings · page size must be positive ")
			return
		}
		u.config.PageSize = n
		u.config.NvimConfig = full
		if err = u.config.Save(); err != nil {
			form.SetTitle(" Save failed: " + err.Error())
			return
		}
		u.showConnections()
	}).AddButton("Cancel", u.showConnections)
	form.SetBorder(true).SetTitle(" Settings · page size applies next query · config next launch ")
	u.dialog(form, 75, 12)
}
