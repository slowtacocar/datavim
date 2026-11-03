package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appconfig "datavim/internal/config"
)

func TestCatalogCacheTTLAndStaleFallback(t *testing.T) {
	dir := t.TempDir()
	cache := NewCatalogCache(filepath.Join(dir, "catalog"))
	now := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	calls := 0
	cache.Fetch = func(context.Context, appconfig.Profile) (CatalogData, error) {
		calls++
		return CatalogData{Tables: []TableName{{Database: "db", Schema: "public", Name: "users", Kind: "TABLE"}}, ForeignKeys: []ForeignKey{{Name: "test_fk", Source: TableName{Schema: "public", Name: "users"}, Target: TableName{Schema: "public", Name: "groups"}, Columns: []ForeignKeyColumn{{Source: "group_id", Target: "id"}}}}, PrimaryKeys: []PrimaryKey{{Table: TableName{Schema: "public", Name: "users"}, Columns: []string{"id"}}}, Columns: []ColumnMeta{{Table: TableName{Schema: "public", Name: "users"}, Name: "id", DataType: "uuid"}}}, nil
	}
	var last CatalogSnapshot
	changed := func(s CatalogSnapshot) { last = s }
	profile := appconfig.Profile{"driver": "demo", "password": "never-cache-this"}
	cache.Refresh(context.Background(), "test", profile, false, changed)
	if calls != 1 || last.Loading || last.FetchedAt != now || len(last.Tables) != 1 {
		t.Fatalf("initial refresh: %+v", last)
	}
	data, err := os.ReadFile(cache.path("test"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "never-cache-this") {
		t.Fatal("credential persisted")
	}
	for path, mode := range map[string]os.FileMode{cache.dir: 0700, cache.path("test"): 0600} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("permissions %s: %v", path, err)
		}
	}

	restarted := NewCatalogCache(cache.dir)
	restarted.now = cache.now
	restarted.Fetch = func(context.Context, appconfig.Profile) (CatalogData, error) {
		t.Fatal("fresh cache queried database")
		return CatalogData{}, nil
	}
	restarted.Refresh(context.Background(), "test", profile, false, changed)
	if len(last.Tables) != 1 || len(last.ForeignKeys) != 1 || last.ForeignKeys[0].Columns[0].Source != "group_id" || len(last.PrimaryKeys) != 1 || len(last.Columns) != 1 {
		t.Fatal("table and FK disk cache not loaded")
	}
	now = now.Add(59 * time.Minute)
	cache.Refresh(context.Background(), "test", profile, false, changed)
	if calls != 1 {
		t.Fatal("refreshed before one hour")
	}
	now = now.Add(2 * time.Minute)
	cache.Fetch = func(context.Context, appconfig.Profile) (CatalogData, error) {
		calls++
		return CatalogData{}, errors.New("offline")
	}
	var snapshots []CatalogSnapshot
	cache.Refresh(context.Background(), "test", profile, false, func(s CatalogSnapshot) { snapshots = append(snapshots, s); last = s })
	if calls != 2 || len(snapshots) != 2 || !snapshots[0].Loading || len(snapshots[0].Tables) != 1 || last.Err != "offline" || len(last.Tables) != 1 {
		t.Fatalf("stale cache lost: %+v", snapshots)
	}
	cache.Fetch = func(context.Context, appconfig.Profile) (CatalogData, error) {
		calls++
		return CatalogData{Tables: []TableName{{Schema: "public", Name: "new_table"}}}, nil
	}
	cache.Refresh(context.Background(), "test", profile, true, changed)
	if calls != 3 || last.Tables[0].Name != "new_table" || last.FetchedAt != now {
		t.Fatal("manual refresh did not replace old cache")
	}
}

func TestCatalogRefreshDeduplicatesAndCancels(t *testing.T) {
	cache := NewCatalogCache(t.TempDir())
	var calls atomic.Int64
	started := make(chan struct{})
	cache.Fetch = func(ctx context.Context, _ appconfig.Profile) (CatalogData, error) {
		calls.Add(1)
		close(started)
		<-ctx.Done()
		return CatalogData{}, ctx.Err()
	}
	done := make(chan struct{})
	updates := make(chan CatalogSnapshot, 4)
	go func() {
		defer close(done)
		cache.Refresh(context.Background(), "test", appconfig.Profile{}, false, func(s CatalogSnapshot) { updates <- s })
	}()
	<-started
	cache.Refresh(context.Background(), "test", appconfig.Profile{}, false, func(s CatalogSnapshot) {
		if !s.Loading {
			t.Error("in-flight refresh not shared")
		}
	})
	if calls.Load() != 1 {
		t.Fatal("duplicate refresh")
	}
	cache.Cancel("test")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("refresh did not cancel")
	}
	<-updates
	last := <-updates
	if last.Loading || last.Err != context.Canceled.Error() {
		t.Fatalf("cancel not reported: %+v", last)
	}
}

func TestCatalogIdentityTracksReferencedSnowflakeProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.toml")
	write := func(role string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("[default]\naccount='example'\nuser='tester'\npassword='private'\ndatabase='DB'\nrole='"+role+"'\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	profile := appconfig.Profile{"driver": "snowflake", "connection_name": "default", "connections_file_path": path}
	write("FIRST")
	resolved, first, err := CatalogProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Str("role") != "FIRST" || resolved.Str("driver") != "snowflake" {
		t.Fatal("profile resolution differs from database connection")
	}
	write("SECOND")
	_, second, err := CatalogProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("different roles shared a cache")
	}
}

func TestTableQueryQuotesIdentifiers(t *testing.T) {
	table := TableName{Database: `D"B`, Schema: "strange.schema", Name: `a"b; DROP TABLE users;--`}
	expected := `SELECT * FROM "D""B"."strange.schema"."a""b; DROP TABLE users;--";`
	if got := table.SelectSQL("snowflake"); got != expected {
		t.Fatalf("unsafe or wrong query: %s", got)
	}
	if got := table.SelectSQL("postgresql"); strings.Contains(got, `"D""B"`) {
		t.Fatal("Postgres query included cross-database qualifier")
	}
}

func TestIntrospectionDoesNotConsumeTabStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	profile := appconfig.Profile{"driver": "demo"}
	db, err := testConnectDatabase(ctx, profile, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pager, view, err := db.StartQuery(ctx, "SELECT * FROM demo", 200)
	if err != nil {
		t.Fatal(err)
	}
	defer pager.Close()
	tables, err := testIntrospectTables(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || tables[0].Name != "demo" {
		t.Fatalf("unexpected metadata: %+v", tables)
	}
	next, err := pager.Move(1)
	if err != nil || view.Result.Rows[0][0].Text != "1" || next.Result.Rows[0][0].Text != "201" {
		t.Fatal("introspection disturbed query stream")
	}
}

func TestLiveTableIntrospection(t *testing.T) {
	if os.Getenv("DATAVIM_LIVE_TESTS") == "" {
		t.Skip("set DATAVIM_LIVE_TESTS=1")
	}
	config, err := appconfig.Load(appconfig.Path(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range config.Names() {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			profile, _, err := CatalogProfile(config.Connections[name])
			if err != nil {
				t.Fatal(err)
			}
			tables, err := testIntrospectTables(ctx, profile)
			if err != nil {
				t.Fatal(err)
			}
			if len(tables) == 0 {
				t.Fatal("no visible tables returned")
			}
			for _, table := range tables {
				if !profile.SchemaEnabled(table.Schema) {
					t.Fatal("disabled schema returned by introspection")
				}
				if table.Schema == "" || table.Name == "" || profile.Str("driver") == "snowflake" && table.Database == "" {
					t.Fatal("incomplete table identity")
				}
			}
			t.Logf("introspected %d tables/views", len(tables))
		})
	}
}
