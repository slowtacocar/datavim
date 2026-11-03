package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// The subprocess simulates AWS's streaming device-code output without changing
// the user's credential cache or requiring a browser approval.
func TestAuthCLIHelper(t *testing.T) {
	mode := os.Getenv("DATAVIM_AUTH_HELPER")
	if mode == "" {
		return
	}
	for _, required := range []string{"sso", "login", "--use-device-code", "--no-browser", "--profile", "root_db"} {
		found := false
		for _, arg := range os.Args {
			if arg == required {
				found = true
			}
		}
		if !found {
			fmt.Fprintln(os.Stderr, "missing flag", required)
			os.Exit(2)
		}
	}
	fmt.Println("To sign in, use a web browser to open the page:")
	fmt.Print("https://device.sso.us-east-1.")
	time.Sleep(15 * time.Millisecond)
	fmt.Println("amazonaws.com/")
	fmt.Println("Then enter the code:")
	fmt.Println("ABCD-EFGH")
	if mode == "failure" {
		fmt.Fprintln(os.Stderr, "Access denied by the identity provider")
		os.Exit(1)
	}
	for {
		if marker := os.Getenv("DATAVIM_AUTH_MARKER"); marker != "" {
			if _, err := os.Stat(marker); err == nil {
				fmt.Println("Successfully logged in")
				os.Exit(0)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func authHelperCommand(ctx context.Context, _ string, args ...string) *exec.Cmd {
	command := append([]string{"-test.run=^TestAuthCLIHelper$", "--"}, args...)
	return exec.CommandContext(ctx, os.Args[0], command...)
}
func TestDeviceLoginStreamsCodeBeforeCompletion(t *testing.T) {
	t.Setenv("DATAVIM_AUTH_HELPER", "success")
	marker := filepath.Join(t.TempDir(), "approved")
	t.Setenv("DATAVIM_AUTH_MARKER", marker)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	progress := make(chan AuthProgress, 20)
	ctx = context.WithValue(ctx, authProgressKey{}, func(p AuthProgress) { progress <- p })
	done := make(chan error, 1)
	go func() { done <- deviceLogin(ctx, "root_db", authHelperCommand) }()
	received := false
	for !received {
		select {
		case p := <-progress:
			if p.Code == "ABCD-EFGH" {
				if p.URL != "https://device.sso.us-east-1.amazonaws.com/" {
					t.Fatalf("incomplete URL: %q", p.URL)
				}
				received = true
			}
		case err := <-done:
			t.Fatalf("process exited before browser approval: %v", err)
		case <-ctx.Done():
			t.Fatal("device code was not streamed while process waited")
		}
	}
	select {
	case err := <-done:
		t.Fatalf("login completed before approval: %v", err)
	default:
	}
	os.WriteFile(marker, []byte("approved"), 0600)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestDeviceLoginFailureAndCancellation(t *testing.T) {
	t.Setenv("DATAVIM_AUTH_HELPER", "failure")
	if err := deviceLogin(context.Background(), "root_db", authHelperCommand); err == nil || !strings.Contains(err.Error(), "Access denied") {
		t.Fatalf("CLI error was hidden: %v", err)
	}
	t.Setenv("DATAVIM_AUTH_HELPER", "wait")
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	ctx = context.WithValue(ctx, authProgressKey{}, func(p AuthProgress) {
		if p.Code != "" {
			once.Do(cancel)
		}
	})
	if err := deviceLogin(ctx, "root_db", authHelperCommand); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation became auth failure: %v", err)
	}
}
func TestIAMRenewalRetriesOnlyAfterLogin(t *testing.T) {
	count := 0
	logins := 0
	token, err := tokenWithSSORenewal(context.Background(), "root_db", func() (string, error) {
		count++
		if count == 1 {
			return "", errors.New("SSO token has expired")
		}
		return "fresh-token", nil
	}, func(context.Context, string) error { logins++; return nil })
	if err != nil || token != "fresh-token" || logins != 1 || count != 2 {
		t.Fatalf("renewal did not retry correctly: %d %d %v", count, logins, err)
	}
	_, err = tokenWithSSORenewal(context.Background(), "bad", func() (string, error) { return "", errors.New("profile does not exist") }, func(context.Context, string) error { t.Fatal("non-SSO failure started a login"); return nil })
	if err == nil || !strings.Contains(err.Error(), "profile does not exist") {
		t.Fatal("original credential error was hidden")
	}
}
func TestAuthPaneStatusCopyAndCancel(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(u.closeDialog)
	waitUI(t, u, func() bool { return !u.modal })
	var ctx context.Context
	u.post(func() {
		u.busy = true
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(u.WorkspaceTab.ctx)
		u.queryCancel = cancel
		ctx = u.authContext(ctx, u.WorkspaceTab)
		reportAuth(ctx, AuthProgress{Profile: "root_db", URL: "https://device.sso.us-east-1.amazonaws.com/", Code: "ABCD-EFGH", Waiting: true, Message: "Waiting for browser approval"})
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
	u.post(func() { u.operationError(u.WorkspaceTab, ctx.Err(), "Connection") })
	waitUI(t, u, func() bool { return !u.busy && !u.auth.Waiting })
	if page, _ := u.results.GetFrontPage(); page != "table" {
		t.Fatalf("cancel left an auth error pane: %s", page)
	}
	if !strings.Contains(u.status.GetText(false), "sign-in cancelled") {
		t.Fatal("cancel was not reported clearly")
	}
}
