package tui

import (
	"context"
	"fmt"
	"time"

	"github.com/rivo/tview"

	"datavim/internal/updater"
)

func (u *Workbench) StartUpdateCheck() {
	repo, executable := updater.InstallationRepo()
	if repo == "" {
		return
	}
	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		ctx, cancel := context.WithTimeout(u.ctx, 12*time.Second)
		defer cancel()
		update, err := updater.Check(ctx, repo, executable)
		if err == nil && update != nil {
			u.post(func() { u.appUpdate = update })
		}
	}()
}
func (u *Workbench) showAppUpdate() {
	update := u.appUpdate
	if update == nil || u.modal {
		return
	}
	u.appUpdate = nil
	text := fmt.Sprintf("datavim has %d new commit(s) on %s.\n\nUpdate with git pull --ff-only and rebuild?\nYour current session stays open; restart dvim after updating.", update.Behind, update.Branch)
	modal := tview.NewModal().SetText(text).AddButtons([]string{"Later", "Update"}).SetDoneFunc(func(_ int, label string) {
		u.closeDialog()
		if label != "Update" {
			return
		}
		u.runAppUpdate(update)
	})
	u.dialog(modal, 76, 12)
}
func (u *Workbench) runAppUpdate(update *updater.AppUpdate) {
	status := tview.NewTextView().SetText("Updating source and rebuilding dvim…\nThe current session will stay open.")
	status.SetBorder(true).SetTitle(" Update ")
	u.dialog(status, 76, 8)

	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		ctx, cancel := context.WithTimeout(u.ctx, 5*time.Minute)
		defer cancel()
		err := updater.Install(ctx, update)
		u.post(func() {
			message := "Update installed. Restart dvim when you're ready to use it."
			if err != nil {
				message = "Update failed: " + err.Error()
			}
			if _, front := u.pages.GetFrontPage(); front == status {
				modal := tview.NewModal().SetText(message).AddButtons([]string{"OK"}).SetDoneFunc(func(int, string) { u.closeDialog() })
				u.dialog(modal, 86, 12)
			} else {
				u.status.SetText(message)
			}
		})
	}()
}
