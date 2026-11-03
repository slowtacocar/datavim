package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func updateGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}
func updateCommit(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	updateGit(t, dir, "add", "marker")
	updateGit(t, dir, "commit", "-m", text)
}
func updateFixture(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	updateGit(t, root, "init", "--bare", "--initial-branch=main", remote)
	writer := filepath.Join(root, "writer")
	updateGit(t, root, "clone", remote, writer)
	updateGit(t, writer, "config", "user.name", "Test")
	updateGit(t, writer, "config", "user.email", "test@example.com")
	updateCommit(t, writer, "initial")
	updateGit(t, writer, "push", "-u", "origin", "main")
	client := filepath.Join(root, "client")
	updateGit(t, root, "clone", remote, client)
	updateGit(t, client, "config", "user.name", "Test")
	updateGit(t, client, "config", "user.email", "test@example.com")
	return writer, client
}
func TestUpdateCheckAndFastForward(t *testing.T) {
	writer, client := updateFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if u, err := checkAppUpdate(ctx, client, "dvim"); err != nil || u != nil {
		t.Fatal("up-to-date checkout prompted", u, err)
	}
	updateCommit(t, writer, "new version")
	updateGit(t, writer, "push")
	u, err := checkAppUpdate(ctx, client, "dvim")
	if err != nil || u == nil || u.Behind != 1 {
		t.Fatal("remote update not found", u, err)
	}
	if b, _ := os.ReadFile(filepath.Join(client, "marker")); string(b) != "initial" {
		t.Fatal("checking changed checkout")
	}
	os.WriteFile(filepath.Join(client, "local-file"), []byte("local changes"), 0600)
	if err = pullAppUpdate(ctx, u); err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Fatal("dirty checkout updated", err)
	}
	os.Remove(filepath.Join(client, "local-file"))
	if err = pullAppUpdate(ctx, u); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(client, "marker")); string(b) != "new version" {
		t.Fatal("accepted update did not pull")
	}
	if next, err := checkAppUpdate(ctx, client, "dvim"); err != nil || next != nil {
		t.Fatal("same update prompted twice", err)
	}
}
func TestUpdateRefusesDivergenceAndBranchChanges(t *testing.T) {
	writer, client := updateFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	updateCommit(t, writer, "remote")
	updateGit(t, writer, "push")
	u, err := checkAppUpdate(ctx, client, "dvim")
	if err != nil || u == nil {
		t.Fatal(err)
	}
	updateGit(t, client, "checkout", "-b", "other")
	if err = pullAppUpdate(ctx, u); err == nil || !strings.Contains(err.Error(), "branch changed") {
		t.Fatal("branch change accepted", err)
	}
	updateGit(t, client, "checkout", "main")
	updateCommit(t, client, "local")
	if err = pullAppUpdate(ctx, u); err == nil || !strings.Contains(err.Error(), "diverged") {
		t.Fatal("divergence accepted", err)
	}
	if b, _ := os.ReadFile(filepath.Join(client, "marker")); string(b) != "local" {
		t.Fatal("diverged checkout changed")
	}
}
func TestStartupUpdatePromptWaitsForDialogAndCanDecline(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() { u.appUpdate = &AppUpdate{Branch: "main", Behind: 2} })
	waitUI(t, u, func() bool { return u.appUpdate != nil && u.modal })
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	waitUI(t, u, func() bool { return u.appUpdate == nil && u.modal })
	screen.InjectKey(tcell.KeyEnter, 0, 0) // Later is the default.
	waitUI(t, u, func() bool { return !u.modal })
}
