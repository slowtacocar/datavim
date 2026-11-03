package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"datavim/internal/database"
)

func TestAuthPaneStatusCopyAndCancel(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	var ctx context.Context
	u.post(func() {
		u.busy = true
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(u.workspaceTab.ctx)
		u.queryCancel = cancel
		ctx = u.authContext(ctx, u.workspaceTab)
		database.ReportAuth(ctx, database.AuthProgress{Profile: "root_db", URL: "https://device.sso.us-east-1.amazonaws.com/", Code: "ABCD-EFGH", Waiting: true, Message: "Waiting for browser approval"})
	})
	waitUI(t, u, func() bool { page, _ := u.results.GetFrontPage(); return page == "auth" && u.auth.Code == "ABCD-EFGH" })
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return strings.Contains(u.status.GetText(false), "Waiting for AWS sign-in") })
	if strings.Contains(u.status.GetText(false), "already running") {
		t.Fatal("login was presented as an unexplained busy operation")
	}
	screen.InjectKey(tcell.KeyF3, 0, 0)
	waitUI(t, u, func() bool { return string(screen.GetClipboardData()) == "https://device.sso.us-east-1.amazonaws.com/" })
	screen.InjectKey(tcell.KeyF4, 0, 0)
	waitUI(t, u, func() bool { return ctx.Err() != nil })
	u.post(func() { u.operationError(u.workspaceTab, ctx.Err(), "Connection") })
	waitUI(t, u, func() bool { return !u.busy && !u.auth.Waiting })
	if page, _ := u.results.GetFrontPage(); page != "table" {
		t.Fatalf("cancel left an auth error pane: %s", page)
	}
	if !strings.Contains(u.status.GetText(false), "sign-in cancelled") {
		t.Fatal("cancel was not reported clearly")
	}
}
