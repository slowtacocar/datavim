package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const catalogTTL = time.Hour
const catalogVersion = 3

type TableName struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

func quoteIdentifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func (t TableName) label(driver string) string {
	if driver == "snowflake" {
		return t.Database + "." + t.Schema + "." + t.Name
	}
	return t.Schema + "." + t.Name
}
func (t TableName) SelectSQL(driver string) string {
	parts := []string{t.Schema, t.Name}
	if driver == "snowflake" {
		parts = append([]string{t.Database}, parts...)
	}
	for i := range parts {
		parts[i] = quoteIdentifier(parts[i])
	}
	return "SELECT * FROM " + strings.Join(parts, ".") + ";"
}

// Resolve external profile references before hashing, so changing a Snowflake
// role/database or libpq connection settings invalidates its metadata cache.
// Neither credentials nor connection settings are written to the cache.
func catalogProfile(profile Profile) (Profile, string, error) {
	p, err := profile.expanded()
	if err != nil {
		return nil, "", err
	}
	driver := p.str("driver")
	var identity any = p
	if driver == "snowflake" {
		p, err = snowflakeOptions(p)
		if err != nil {
			return nil, "", err
		}
		p["driver"] = "snowflake"
		identity = p
	} else if driver == "postgres" || driver == "postgresql" {
		cfg, err := postgresConfig(p)
		if err != nil {
			return nil, "", err
		}
		identity = struct {
			Profile                        Profile
			Host, Database, User, Password string
			Port                           uint16
			Runtime                        map[string]string
		}{p, cfg.Host, cfg.Database, cfg.User, cfg.Password, cfg.Port, cfg.RuntimeParams}
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return nil, "", err
	}
	return p, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func introspectTables(ctx context.Context, profile Profile) ([]TableName, error) {
	db, err := connectDatabase(ctx, profile, 200)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return introspectTableNames(ctx, profile, db)
}
func introspectTableNames(ctx context.Context, profile Profile, db *Database) ([]TableName, error) {
	var args []any
	query := `SELECT '' AS catalog, 'main' AS schema, name, type FROM main.sqlite_schema WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name`
	if db.pg != nil {
		query = `SELECT pg_catalog.current_database(), n.nspname, c.relname,
 CASE c.relkind WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' WHEN 'f' THEN 'FOREIGN TABLE' ELSE 'TABLE' END
 FROM pg_catalog.pg_class AS c JOIN pg_catalog.pg_namespace AS n ON n.oid=c.relnamespace
 WHERE c.relkind IN ('r','p','v','m','f') AND n.nspname !~ '^pg_'
 AND n.nspname <> 'information_schema' AND pg_catalog.has_schema_privilege(n.oid,'USAGE')
 AND pg_catalog.has_table_privilege(c.oid,'SELECT')`
		if schemas := profile.schemas(); len(schemas) > 0 {
			query += ` AND n.nspname = ANY($1::text[])`
			args = append(args, schemas)
		}
		query += ` ORDER BY n.nspname,c.relname`
		rows, err := db.pg.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanTableNames(rows.Next, rows.Scan, rows.Err)
	}
	if db.driver == "snowflake" {
		var database *string
		if err := db.sql.QueryRowContext(ctx, "SELECT CURRENT_DATABASE()").Scan(&database); err != nil {
			return nil, err
		}
		if database == nil || *database == "" {
			return nil, fmt.Errorf("select a database in this Snowflake connection before searching tables")
		}
		query = "SELECT TABLE_CATALOG,TABLE_SCHEMA,TABLE_NAME,TABLE_TYPE FROM " + quoteIdentifier(*database) + `."INFORMATION_SCHEMA"."TABLES" WHERE TABLE_SCHEMA <> 'INFORMATION_SCHEMA'`
		if schemas := profile.schemas(); len(schemas) > 0 {
			placeholders := make([]string, len(schemas))
			for i, schema := range schemas {
				placeholders[i] = "?"
				args = append(args, strings.ToUpper(schema))
			}
			query += ` AND UPPER(TABLE_SCHEMA) IN (` + strings.Join(placeholders, ",") + `)`
		}
		query += ` ORDER BY TABLE_SCHEMA,TABLE_NAME`
	}
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables, err := scanTableNames(rows.Next, rows.Scan, rows.Err)
	if err != nil {
		return nil, err
	}
	filtered := tables[:0]
	for _, table := range tables {
		if profile.schemaEnabled(table.Schema) {
			filtered = append(filtered, table)
		}
	}
	return filtered, nil
}
func scanTableNames(next func() bool, scan func(...any) error, rowsErr func() error) ([]TableName, error) {
	tables := make([]TableName, 0)
	for next() {
		var t TableName
		if err := scan(&t.Database, &t.Schema, &t.Name, &t.Kind); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return tables, rowsErr()
}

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
	fetch   func(context.Context, Profile) (CatalogData, error)
}

func newCatalogCache(dir string) *CatalogCache {
	return &CatalogCache{dir: dir, entries: map[string]*catalogEntry{}, now: time.Now, fetch: introspectCatalog}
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
func (c *CatalogCache) Refresh(ctx context.Context, key string, p Profile, force bool, changed func(CatalogSnapshot)) {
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
	data, err := c.fetch(refreshCtx, p)
	if refreshCtx.Err() != nil {
		err = refreshCtx.Err()
	}
	if err == nil {
		sort.Slice(data.Tables, func(i, j int) bool {
			return data.Tables[i].label(p.str("driver")) < data.Tables[j].label(p.str("driver"))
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
