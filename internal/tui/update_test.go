package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	"datavim/internal/updater"
)

func TestStartupUpdatePromptWaitsForDialogAndCanDecline(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() { u.appUpdate = &updater.AppUpdate{Branch: "main", Behind: 2} })
	waitUI(t, u, func() bool { return u.appUpdate != nil && u.modal })
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	waitUI(t, u, func() bool { return u.appUpdate == nil && u.modal })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return !u.modal })
}
