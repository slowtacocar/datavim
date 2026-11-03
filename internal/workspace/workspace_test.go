package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceAtomicPersistenceAndRevisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state/workspace.json")
	store, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	state := Workspace{Version: 1, Active: "second", Tabs: []SavedTab{{ID: "first", Title: "Query 1", Connection: "PostgreSQL", Buffer: BufferSnapshot{Lines: []string{"SELECT '雪';", ""}, Filename: "/tmp/query.sql", Cursor: [2]int{1, 7}, Modified: true}}, {ID: "second", Title: "Query 2", Connection: "Snowflake", Buffer: BufferSnapshot{Lines: []string{"SELECT 2;"}}}}}
	if err = store.Save(state, 2); err != nil {
		t.Fatal(err)
	}
	stale := Workspace{Version: 1, Active: "stale"}
	if err = store.Save(stale, 1); err != nil {
		t.Fatal(err)
	}
	_, saved, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Tabs) != 2 || saved.Active != "second" || saved.Tabs[0].Buffer.Lines[0] != "SELECT '雪';" || saved.Tabs[0].Buffer.Cursor != [2]int{1, 7} || !saved.Tabs[0].Buffer.Modified {
		t.Fatalf("workspace did not round trip: %+v", saved)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("workspace must be private")
	}
}
