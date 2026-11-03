package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type BufferSnapshot struct {
	Lines    []string `json:"lines" msgpack:"lines"`
	Filename string   `json:"filename,omitempty" msgpack:"filename"`
	Cursor   [2]int   `json:"cursor" msgpack:"cursor"`
	Modified bool     `json:"modified" msgpack:"modified"`
	Revision int      `json:"-" msgpack:"revision"`
}
type SavedTab struct {
	Kind       string         `json:"kind,omitempty"`
	Table      *TableName     `json:"table,omitempty"`
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Connection string         `json:"connection,omitempty"`
	Buffer     BufferSnapshot `json:"buffer"`
}
type Workspace struct {
	Version int        `json:"version"`
	Active  string     `json:"active"`
	Tabs    []SavedTab `json:"tabs"`
}
type WorkspaceStore struct {
	path     string
	mu       sync.Mutex
	revision uint64
}

func loadWorkspace(path string) (*WorkspaceStore, Workspace, error) {
	store := &WorkspaceStore{path: path}
	var state Workspace
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return store, state, nil
	}
	if err != nil {
		return store, state, err
	}
	if err = json.Unmarshal(data, &state); err != nil {
		return store, state, fmt.Errorf("read workspace: %w", err)
	}
	if state.Version != 1 {
		return store, state, fmt.Errorf("unsupported workspace version %d", state.Version)
	}
	return store, state, nil
}

// Revisions prevent a queued autosave from replacing a newer shutdown snapshot.
func (s *WorkspaceStore) Save(state Workspace, revision uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision <= s.revision {
		return nil
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".workspace-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), s.path); err != nil {
		return err
	}
	s.revision = revision
	return nil
}

type workspaceSave struct {
	state    Workspace
	revision uint64
}
