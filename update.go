package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rivo/tview"
)

type AppUpdate struct {
	Repo, Executable, Branch string
	Behind                   int
}

func gitOutput(ctx context.Context, repo string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	if os.Getenv("GIT_SSH_COMMAND") == "" {
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=5")
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
func installationRepo() (string, string) {
	executable, err := os.Executable()
	if err != nil {
		return "", ""
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return "", ""
	}
	dir := filepath.Dir(executable)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	root, err := gitOutput(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", ""
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil || !strings.HasPrefix(string(data), "module datavim\n") {
		return "", ""
	}
	return root, executable
}
func checkAppUpdate(ctx context.Context, repo, executable string) (*AppUpdate, error) {
	branch, err := gitOutput(ctx, repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return nil, err
	}
	remote, err := gitOutput(ctx, repo, "config", "--get", "branch."+branch+".remote")
	if err != nil || remote == "." {
		return nil, err
	}
	if _, err = gitOutput(ctx, repo, "fetch", "--quiet", "--no-tags", remote); err != nil {
		return nil, err
	}
	count, err := gitOutput(ctx, repo, "rev-list", "--count", "HEAD..@{upstream}")
	if err != nil {
		return nil, err
	}
	behind, err := strconv.Atoi(count)
	if err != nil || behind == 0 {
		return nil, err
	}
	return &AppUpdate{Repo: repo, Executable: executable, Branch: branch, Behind: behind}, nil
}
func pullAppUpdate(ctx context.Context, update *AppUpdate) error {
	branch, err := gitOutput(ctx, update.Repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return err
	}
	if branch != update.Branch {
		return fmt.Errorf("branch changed since update check; restart to check again")
	}
	status, err := gitOutput(ctx, update.Repo, "status", "--porcelain")
	if err != nil {
		return err
	}
	if status != "" {
		return fmt.Errorf("checkout has local changes; commit or stash them before updating")
	}
	if _, err = gitOutput(ctx, update.Repo, "merge-base", "--is-ancestor", "HEAD", "@{upstream}"); err != nil {
		return fmt.Errorf("local branch has diverged; update the checkout manually")
	}
	_, err = gitOutput(ctx, update.Repo, "pull", "--ff-only")
	return err
}
func installAppUpdate(ctx context.Context, update *AppUpdate) error {
	if err := pullAppUpdate(ctx, update); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", update.Executable, ".")
	cmd.Dir = update.Repo
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("source updated but rebuild failed: %w\n%s\nRun make install in %s", err, out, update.Repo)
	}
	return nil
}
func (u *Workbench) startUpdateCheck() {
	repo, executable := installationRepo()
	if repo == "" {
		return
	}
	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		ctx, cancel := context.WithTimeout(u.ctx, 12*time.Second)
		defer cancel()
		update, err := checkAppUpdate(ctx, repo, executable)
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
func (u *Workbench) runAppUpdate(update *AppUpdate) {
	status := tview.NewTextView().SetText("Updating source and rebuilding dvim…\nThe current session will stay open.")
	status.SetBorder(true).SetTitle(" Update ")
	u.dialog(status, 76, 8)
	// Escape can dismiss the progress dialog without interrupting the build.
	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		ctx, cancel := context.WithTimeout(u.ctx, 5*time.Minute)
		defer cancel()
		err := installAppUpdate(ctx, update)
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
