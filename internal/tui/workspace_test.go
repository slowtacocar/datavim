package tui

import (
	"os"
	"path/filepath"
	"testing"

	appconfig "datavim/internal/config"
	"datavim/internal/testutil"
)

func TestInvalidWorkspaceIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.json")
	original := []byte("{broken workspace")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := appconfig.Load(filepath.Join(dir, "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	screen := testutil.Simulation(t, 80, 24)
	u := New(screen, c)
	if u.workspaceErr == nil {
		t.Fatal("invalid workspace was silently accepted")
	}
	u.queueWorkspaceSave()
	if err = u.saveWorkspaceOnExit(); err == nil {
		t.Fatal("save should preserve malformed original")
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(original) {
		t.Fatal("invalid workspace was overwritten")
	}
	u.cancel()
}
