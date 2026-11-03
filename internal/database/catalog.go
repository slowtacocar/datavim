package database

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	appconfig "datavim/internal/config"
)

const catalogTTL = time.Hour
const catalogVersion = 3

type catalogFile struct {
	Version       int          `json:"version"`
	Key           string       `json:"key"`
	FetchedAt     time.Time    `json:"fetched_at"`
	Tables        []TableName  `json:"tables"`
	ForeignKeys   []ForeignKey `json:"foreign_keys,omitempty"`
	RelationError string       `json:"relation_error,omitempty"`
	PrimaryKeys   []PrimaryKey `json:"primary_keys,omitempty"`
	Columns       []ColumnMeta `json:"columns,omitempty"`
	EditError     string       `json:"edit_error,omitempty"`
}
type CatalogSnapshot struct {
	Revision      uint64
	Tables        []TableName
	ForeignKeys   []ForeignKey
	RelationError string
	PrimaryKeys   []PrimaryKey
	Columns       []ColumnMeta
	EditError     string
	FetchedAt     time.Time
	Loading       bool
	Err           string
	Auth          AuthProgress
}
type catalogEntry struct {
	snapshot  CatalogSnapshot
	attempted time.Time
	cancel    context.CancelFunc
}
type CatalogCache struct {
	mu      sync.Mutex
	dir     string
	entries map[string]*catalogEntry
	now     func() time.Time
	Fetch   func(context.Context, appconfig.Profile) (CatalogData, error)
}

func NewCatalogCache(dir string, loaders ...func(context.Context, appconfig.Profile) (CatalogData, error)) *CatalogCache {
	fetch := introspectCatalog
	if len(loaders) > 0 && loaders[0] != nil {
		fetch = loaders[0]
	}
	return &CatalogCache{dir: dir, entries: map[string]*catalogEntry{}, now: time.Now, Fetch: fetch}
}
func (c *CatalogCache) path(key string) string { return filepath.Join(c.dir, key+".json") }
func (c *CatalogCache) load(key string) CatalogSnapshot {
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return CatalogSnapshot{}
	}
	var file catalogFile
	if json.Unmarshal(data, &file) != nil || file.Version != catalogVersion || file.Key != key || file.FetchedAt.IsZero() {
		return CatalogSnapshot{}
	}
	return CatalogSnapshot{Tables: file.Tables, ForeignKeys: file.ForeignKeys, RelationError: file.RelationError, PrimaryKeys: file.PrimaryKeys, Columns: file.Columns, EditError: file.EditError, FetchedAt: file.FetchedAt}
}
func (c *CatalogCache) save(key string, s CatalogSnapshot) error {
	data, err := json.Marshal(catalogFile{Version: catalogVersion, Key: key, FetchedAt: s.FetchedAt, Tables: s.Tables, ForeignKeys: s.ForeignKeys, RelationError: s.RelationError, PrimaryKeys: s.PrimaryKeys, Columns: s.Columns, EditError: s.EditError})
	if err != nil {
		return err
	}
	if err = os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(c.dir, ".catalog-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), c.path(key))
}

// Refresh returns cached data first, then replaces stale data in the background
// caller. Concurrent tabs share one refresh per resolved connection identity.
func (c *CatalogCache) Refresh(ctx context.Context, key string, p appconfig.Profile, force bool, changed func(CatalogSnapshot)) {
	c.mu.Lock()
	e := c.entries[key]
	if e == nil {
		e = &catalogEntry{snapshot: c.load(key)}
		c.entries[key] = e
	}
	now := c.now()
	fresh := !e.snapshot.FetchedAt.IsZero() && now.Sub(e.snapshot.FetchedAt) < catalogTTL && !e.snapshot.FetchedAt.After(now)
	if e.snapshot.Loading || !force && (fresh || !e.attempted.IsZero() && now.Sub(e.attempted) < 5*time.Minute) {
		s := e.snapshot
		c.mu.Unlock()
		changed(s)
		return
	}
	refreshCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	e.cancel = cancel
	e.attempted = now
	e.snapshot.Revision++
	e.snapshot.Loading = true
	e.snapshot.Err = ""
	e.snapshot.Auth = AuthProgress{}
	s := e.snapshot
	c.mu.Unlock()
	changed(s)
	defer cancel()
	refreshCtx = context.WithValue(refreshCtx, authProgressKey{}, func(progress AuthProgress) {
		c.mu.Lock()
		e.snapshot.Revision++
		e.snapshot.Auth = progress
		s := e.snapshot
		c.mu.Unlock()
		changed(s)
	})
	data, err := c.Fetch(refreshCtx, p)
	if refreshCtx.Err() != nil {
		err = refreshCtx.Err()
	}
	if err == nil {
		sort.Slice(data.Tables, func(i, j int) bool {
			return data.Tables[i].Label(p.Str("driver")) < data.Tables[j].Label(p.Str("driver"))
		})
	}
	c.mu.Lock()
	e.snapshot.Revision++
	e.snapshot.Loading = false
	e.snapshot.Auth = AuthProgress{}
	e.cancel = nil
	if err != nil {
		e.snapshot.Err = err.Error()
	} else {
		e.snapshot.Tables = data.Tables
		e.snapshot.PrimaryKeys = data.PrimaryKeys
		e.snapshot.Columns = data.Columns
		e.snapshot.EditError = data.EditError
		if data.RelationError == "" {
			e.snapshot.ForeignKeys = data.ForeignKeys
		}
		e.snapshot.RelationError = data.RelationError
		e.snapshot.FetchedAt = c.now()
		if err := c.save(key, e.snapshot); err != nil {
			e.snapshot.Err = "Metadata loaded, but disk cache could not be saved: " + err.Error()
		}
	}
	s = e.snapshot
	c.mu.Unlock()
	changed(s)
}
func (c *CatalogCache) Cancel(key string) {
	c.mu.Lock()
	e := c.entries[key]
	var cancel context.CancelFunc
	if e != nil {
		cancel = e.cancel
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
