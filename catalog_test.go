package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestCatalogCacheTTLAndStaleFallback(t *testing.T) {
	dir := t.TempDir()
	cache := newCatalogCache(filepath.Join(dir, "catalog"))
	now := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	calls := 0
	cache.fetch = func(context.Context, Profile) (CatalogData, error) {
		calls++
		return CatalogData{Tables: []TableName{{Database: "db", Schema: "public", Name: "users", Kind: "TABLE"}}, ForeignKeys: []ForeignKey{{Name: "test_fk", Source: TableName{Schema: "public", Name: "users"}, Target: TableName{Schema: "public", Name: "groups"}, Columns: []ForeignKeyColumn{{Source: "group_id", Target: "id"}}}}, PrimaryKeys: []PrimaryKey{{Table: TableName{Schema: "public", Name: "users"}, Columns: []string{"id"}}}, Columns: []ColumnMeta{{Table: TableName{Schema: "public", Name: "users"}, Name: "id", DataType: "uuid"}}}, nil
	}
	var last CatalogSnapshot
	changed := func(s CatalogSnapshot) { last = s }
	profile := Profile{"driver": "demo", "password": "never-cache-this"}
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
	// Restart uses the disk cache without a database connection.
	restarted := newCatalogCache(cache.dir)
	restarted.now = cache.now
	restarted.fetch = func(context.Context, Profile) (CatalogData, error) {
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
	cache.fetch = func(context.Context, Profile) (CatalogData, error) {
		calls++
		return CatalogData{}, errors.New("offline")
	}
	var snapshots []CatalogSnapshot
	cache.Refresh(context.Background(), "test", profile, false, func(s CatalogSnapshot) { snapshots = append(snapshots, s); last = s })
	if calls != 2 || len(snapshots) != 2 || !snapshots[0].Loading || len(snapshots[0].Tables) != 1 || last.Err != "offline" || len(last.Tables) != 1 {
		t.Fatalf("stale cache lost: %+v", snapshots)
	}
	cache.fetch = func(context.Context, Profile) (CatalogData, error) {
		calls++
		return CatalogData{Tables: []TableName{{Schema: "public", Name: "new_table"}}}, nil
	}
	cache.Refresh(context.Background(), "test", profile, true, changed)
	if calls != 3 || last.Tables[0].Name != "new_table" || last.FetchedAt != now {
		t.Fatal("manual refresh did not replace old cache")
	}
}

func TestCatalogRefreshDeduplicatesAndCancels(t *testing.T) {
	cache := newCatalogCache(t.TempDir())
	var calls atomic.Int64
	started := make(chan struct{})
	cache.fetch = func(ctx context.Context, _ Profile) (CatalogData, error) {
		calls.Add(1)
		close(started)
		<-ctx.Done()
		return CatalogData{}, ctx.Err()
	}
	done := make(chan struct{})
	updates := make(chan CatalogSnapshot, 4)
	go func() {
		defer close(done)
		cache.Refresh(context.Background(), "test", Profile{}, false, func(s CatalogSnapshot) { updates <- s })
	}()
	<-started
	cache.Refresh(context.Background(), "test", Profile{}, false, func(s CatalogSnapshot) {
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
	profile := Profile{"driver": "snowflake", "connection_name": "default", "connections_file_path": path}
	write("FIRST")
	resolved, first, err := catalogProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.str("role") != "FIRST" || resolved.str("driver") != "snowflake" {
		t.Fatal("profile resolution differs from database connection")
	}
	write("SECOND")
	_, second, err := catalogProfile(profile)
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
	profile := Profile{"driver": "demo"}
	db, err := connectDatabase(ctx, profile, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pager, view, err := db.StartQuery(ctx, "SELECT * FROM demo", 200)
	if err != nil {
		t.Fatal(err)
	}
	defer pager.Close()
	tables, err := introspectTables(ctx, profile)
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

func TestFuzzyTables(t *testing.T) {
	tables := []TableName{{Schema: "public", Name: "subscriptions"}, {Schema: "public", Name: "users"}, {Schema: "users", Name: "other"}, {Schema: "other", Name: "café_雪"}}
	var candidates []tableCandidate
	for _, table := range tables {
		label := table.label("postgresql")
		candidates = append(candidates, tableCandidate{table: table, label: label, name: []rune(strings.ToLower(table.Name)), qualified: []rune(strings.ToLower(label))})
	}
	for query, want := range map[string]string{"subs": "subscriptions", "USRS": "users", "pub subs": "subscriptions", "c雪": "café_雪"} {
		matches := matchTables(query, candidates)
		if len(matches) == 0 || candidates[matches[0].index].table.Name != want {
			t.Fatalf("%s: %+v", query, matches)
		}
	}
	if len(matchTables("zzzz", candidates)) != 0 {
		t.Fatal("nonmatch accepted")
	}
}

func TestUITablePickerOpensAndRunsNewTab(t *testing.T) {
	u, screen, _ := startTestUI(t)
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return u.name == "Demo" && !u.busy && !u.modal })
	source := u.WorkspaceTab
	source.editor.Client().SetBufferLines(0, 0, -1, true, [][]byte{[]byte("SELECT 42")})
	screen.InjectKey(tcell.KeyF5, 0, 0)
	waitUI(t, u, func() bool { return source.pager != nil && !source.busy })
	screen.InjectKey(tcell.KeyCtrlSpace, 0, 0)
	waitUI(t, u, func() bool { return u.tablePicker != nil && u.tablePicker.list.GetItemCount() == 1 })
	screen.InjectKey(tcell.KeyRune, 'd', 0)
	screen.InjectKey(tcell.KeyRune, 'm', 0)
	waitUI(t, u, func() bool { return u.tablePicker.input.GetText() == "dm" && u.tablePicker.list.GetItemCount() == 1 })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool {
		return len(u.tabs) == 2 && u.WorkspaceTab != source && u.pager != nil && !u.busy && u.editor.Ready()
	})
	waitUI(t, u, func() bool {
		return u.isTable() && u.saved.Table.Name == "demo" && strings.Join(u.saved.Buffer.Lines, "\n") == ""
	})
	waitUI(t, u, func() bool {
		return u.name == "Demo" && u.db != source.db && len(u.table.result.Rows) == 200 && source.table.result.Rows[0][0].Text == "42"
	})
	screen.InjectKey(tcell.KeyCtrlSpace, 0, 0)
	waitUI(t, u, func() bool { return u.tablePicker != nil })
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	waitUI(t, u, func() bool { return !u.modal && u.tablePicker == nil && len(u.tabs) == 2 })
}

func TestLiveTableIntrospection(t *testing.T) {
	if os.Getenv("DATAVIM_LIVE_TESTS") == "" {
		t.Skip("set DATAVIM_LIVE_TESTS=1")
	}
	config, err := loadConfig(configPath(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range config.names() {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			profile, _, err := catalogProfile(config.Connections[name])
			if err != nil {
				t.Fatal(err)
			}
			tables, err := introspectTables(ctx, profile)
			if err != nil {
				t.Fatal(err)
			}
			if len(tables) == 0 {
				t.Fatal("no visible tables returned")
			}
			for _, table := range tables {
				if !profile.schemaEnabled(table.Schema) {
					t.Fatal("disabled schema returned by introspection")
				}
				if table.Schema == "" || table.Name == "" || profile.str("driver") == "snowflake" && table.Database == "" {
					t.Fatal("incomplete table identity")
				}
			}
			t.Logf("introspected %d tables/views", len(tables))
		})
	}
}

func BenchmarkTablePicker(b *testing.B) {
	candidates := make([]tableCandidate, 34000)
	for i := range candidates {
		name := fmt.Sprintf("fct_subscriptions_%05d", i)
		label := "ADL.ADL_DAGSTER_PROD." + name
		candidates[i] = tableCandidate{table: TableName{Database: "ADL", Schema: "ADL_DAGSTER_PROD", Name: name}, label: label, name: []rune(name), qualified: []rune(strings.ToLower(label))}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		matchTables("subs", candidates)
	}
}

func TestTablePickerRefreshPreservesQueryAndSelection(t *testing.T) {
	p := &TablePicker{names: []string{"DB"}, connections: map[string]*pickerConnection{"DB": {name: "DB", driver: "postgresql", profile: Profile{}}}, input: tview.NewInputField(), list: tview.NewList(), info: tview.NewTextView(), status: tview.NewTextView()}
	now := time.Now()
	c := TableName{Schema: "public", Name: "c"}
	p.update("DB", CatalogSnapshot{Revision: 1, FetchedAt: now, Tables: []TableName{{Schema: "public", Name: "a"}, {Schema: "public", Name: "b"}, c}})
	p.input.SetText("c")
	p.filter("c")
	p.update("DB", CatalogSnapshot{Revision: 2, FetchedAt: now.Add(time.Second), Tables: []TableName{c}})
	selected, ok := p.selectedTable()
	if !ok || selected != c || p.input.GetText() != "c" {
		t.Fatal("metadata refresh lost search state")
	}
	p.update("DB", CatalogSnapshot{Revision: 1, FetchedAt: now, Tables: nil})
	if p.list.GetItemCount() != 1 {
		t.Fatal("out-of-order refresh replaced fresh metadata")
	}
}

func TestUITablePickerAllConnections(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() {
		u.closeDialog() // Search must work even before the initial tab chooses a connection.
		u.config.Connections["Other demo"] = Profile{"driver": "demo", "enabled_schemas": []string{"main"}}
	})
	waitUI(t, u, func() bool { return !u.modal && u.name == "" })
	screen.InjectKey(tcell.KeyCtrlSpace, 0, 0)
	waitUI(t, u, func() bool { return u.tablePicker != nil && u.tablePicker.list.GetItemCount() == 2 })
	u.post(func() { u.tablePicker.input.SetText("other demo") })
	waitUI(t, u, func() bool { return u.tablePicker.list.GetItemCount() == 1 })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool { return len(u.tabs) == 2 && u.name == "Other demo" && u.pager != nil && !u.busy })
}

func TestPickerSchemaFiltersAndConnectionIdentity(t *testing.T) {
	profile := Profile{"driver": "snowflake", "enabled_schemas": []string{"adl_dagster_prod", "adl_dagster_dev_bobby"}}
	p := &TablePicker{names: []string{"PG", "Snow"}, connections: map[string]*pickerConnection{
		"PG":   {name: "PG", driver: "postgresql", profile: Profile{}},
		"Snow": {name: "Snow", driver: "snowflake", profile: profile},
	}, input: tview.NewInputField(), list: tview.NewList(), info: tview.NewTextView(), status: tview.NewTextView()}
	now := time.Now()
	p.update("PG", CatalogSnapshot{FetchedAt: now, Tables: []TableName{{Schema: "public", Name: "users"}}})
	p.update("Snow", CatalogSnapshot{FetchedAt: now, Tables: []TableName{
		{Database: "ADL", Schema: "ADL_DAGSTER_PROD", Name: "users"},
		{Database: "ADL", Schema: "ADL_DAGSTER_DEV_BOBBY", Name: "users"},
		{Database: "ADL", Schema: "AIRBYTE_DB_PUBLIC", Name: "users"},
		{Database: "ADL", Schema: "FRAGILE_DB_PUBLIC", Name: "users"},
	}})
	if len(p.candidates) != 3 {
		t.Fatalf("unexpected enabled tables: %+v", p.candidates)
	}
	p.input.SetText("snow users")
	p.filter("snow users")
	if p.list.GetItemCount() != 2 {
		t.Fatal("connection name not searchable")
	}
	for _, m := range p.matches {
		candidate := p.candidates[m.index]
		if candidate.connection != "Snow" || candidate.driver != "snowflake" {
			t.Fatal("wrong connection attached to result")
		}
	}
}
