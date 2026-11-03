package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestTableQueryClauses(t *testing.T) {
	table := TableName{Schema: "public", Name: "order"}
	for _, filter := range []string{"", "WHERE id = E'quote''; UNION SELECT \\\\x' ORDER BY id", "-- filter\nORDER BY id DESC", `WHERE id IN (SELECT id FROM other) ORDER BY id`, "WHERE id = $$FROM; SELECT$$"} {
		query, err := tableQuery(table, "postgresql", filter)
		if err != nil || !strings.HasPrefix(query, `SELECT * FROM "public"."order"`) {
			t.Fatalf("%q: %s %v", filter, query, err)
		}
	}
	for _, filter := range []string{"SELECT id FROM other", "FROM other", "WHERE true UNION SELECT id FROM other", "WHERE true; SELECT * FROM other", "WHERE true; DELETE FROM other", "WHERE true GROUP BY id", "WHERE true LIMIT 10"} {
		if _, err := tableQuery(table, "postgresql", filter); err == nil {
			t.Errorf("accepted query-changing filter: %q", filter)
		}
	}
}

func TestForeignKeyNavigationPredicates(t *testing.T) {
	parent := TableName{Database: "db", Schema: "public", Name: "order"}
	child := TableName{Database: "db", Schema: "public", Name: "order_item"}
	fk := ForeignKey{Name: "order_item_order_fk", Source: child, Target: parent, Columns: []ForeignKeyColumn{{Source: "tenant_id", Target: "tenant_id"}, {Source: "order_id", Target: "id"}}}
	value := "asdf'\\\n; DROP TABLE x;--"
	choices, err := relationChoices(parent, "id", []string{"id", "tenant_id"}, []Cell{formatCell(value), formatCell("tenant")}, []ForeignKey{fk}, "postgresql")
	if err != nil || len(choices) != 1 {
		t.Fatalf("inbound relation: %+v %v", choices, err)
	}
	choice := choices[0]
	if choice.Table != child || !strings.Contains(choice.Filter, `"tenant_id" = E'tenant' AND "order_id" = E'asdf''`) {
		t.Fatal(choice.Filter)
	}
	if _, err := tableQuery(choice.Table, "postgresql", choice.Filter); err != nil {
		t.Fatalf("escaped key changed query structure: %v", err)
	}
	choices, err = relationChoices(child, "order_id", []string{"order_id", "tenant_id"}, []Cell{formatCell("asdf"), formatCell("tenant")}, []ForeignKey{fk}, "postgresql")
	if err != nil || len(choices) != 1 || choices[0].Table != parent || choices[0].Filter != `WHERE "tenant_id" = E'tenant' AND "id" = E'asdf'` {
		t.Fatalf("outbound relation: %+v %v", choices, err)
	}
	choices, err = relationChoices(parent, "id", []string{"id", "tenant_id"}, []Cell{formatCell(nil), formatCell("tenant")}, []ForeignKey{fk}, "postgresql")
	if len(choices) != 0 || err == nil {
		t.Fatal("NULL key generated a link")
	}
	choices, _ = relationChoices(parent, "name", []string{"id", "tenant_id", "name"}, []Cell{formatCell("x"), formatCell("t"), formatCell("label")}, []ForeignKey{fk}, "postgresql")
	if len(choices) != 0 {
		t.Fatal("non-key column generated a link")
	}
}

func TestUITableTabSingletonFilterAndRelations(t *testing.T) {
	u, screen, _ := startTestUI(t)
	table := TableName{Schema: "main", Name: "demo", Kind: "table"}
	u.post(func() {
		u.closeDialog()
		u.catalogs.fetch = func(context.Context, Profile) (CatalogData, error) {
			return CatalogData{Tables: []TableName{table}, ForeignKeys: []ForeignKey{{Name: "self_fk", Source: table, Target: table, Columns: []ForeignKeyColumn{{Source: "id", Target: "id"}}}}}, nil
		}
		u.openTableTab("Demo", table, nil)
	})
	waitUI(t, u, func() bool { return u.isTable() && u.editor.Ready() && !u.busy && u.pager != nil && u.table.HasFocus() })
	tab := u.WorkspaceTab
	u.post(func() {
		filter := `WHERE id = '2' ORDER BY id DESC`
		u.openTableTab("Demo", table, &filter)
	})
	waitUI(t, u, func() bool {
		return !tab.busy && tab.table.result != nil && len(tab.table.result.Rows) == 1 && tab.table.result.Rows[0][0].Text == "2"
	})
	u.post(func() { u.openTableTab("Demo", table, nil) })
	waitUI(t, u, func() bool {
		return len(u.tabs) == 2 && u.WorkspaceTab == tab && strings.Contains(strings.Join(tab.saved.Buffer.Lines, "\n"), "ORDER BY")
	})
	u.post(func() { u.app.SetFocus(tab.table) })
	waitUI(t, u, func() bool { return tab.table.HasFocus() })
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModShift)
	waitUI(t, u, func() bool {
		p := u.relationPicker
		if p == nil || p.snapshot.Loading || p.list.GetItemCount() != 1 {
			return false
		}
		primary, secondary := p.list.GetItemText(0)
		_, _, w, h := p.panel.GetRect()
		if primary != "main.demo" || secondary != "" || h != 3 || w > 32 {
			t.Errorf("relation tooltip is not compact: %q / %q, %dx%d", primary, secondary, w, h)
		}
		return true
	})
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool {
		return !u.modal && !tab.busy && tab.pendingTable == nil && strings.Join(tab.saved.Buffer.Lines, "\n") == `WHERE "id" = '2'`
	})
	waitUI(t, u, func() bool { return len(u.tabs) == 2 && u.WorkspaceTab == tab && len(tab.table.result.Rows) == 1 })
	// Reopening through Ctrl+Space focuses the same table and preserves its filter.
	screen.InjectKey(tcell.KeyCtrlSpace, 0, 0)
	waitUI(t, u, func() bool { return u.tablePicker != nil && u.tablePicker.list.GetItemCount() == 1 })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool {
		return !u.modal && u.WorkspaceTab == tab && len(u.tabs) == 2 && strings.Join(tab.saved.Buffer.Lines, "\n") == `WHERE "id" = '2'`
	})
	// A relation request supersedes a running filter without duplicating its tab.
	slow := `WHERE id IN (WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<1000000000) SELECT sum(x) FROM n)`
	u.post(func() { u.openTableTab("Demo", table, &slow) })
	waitUI(t, u, func() bool { return tab.busy })
	u.post(func() { filter := `WHERE id = '3'`; u.openTableTab("Demo", table, &filter) })
	waitUI(t, u, func() bool {
		return !tab.busy && tab.pendingTable == nil && len(tab.table.result.Rows) == 1 && tab.table.result.Rows[0][0].Text == "3"
	})
	if tab != u.WorkspaceTab {
		t.Fatal("table navigation created a duplicate")
	}
}

func TestTableTabWorkspacePersistenceAndDeduplication(t *testing.T) {
	dir := t.TempDir()
	config, err := loadConfig(filepath.Join(dir, "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	config.Connections["Demo"] = Profile{"driver": "demo"}
	table := TableName{Schema: "main", Name: "demo"}
	saved := SavedTab{ID: "table1", Kind: "table", Table: &table, Connection: "Demo", Buffer: BufferSnapshot{Lines: []string{"WHERE id='2' ORDER BY id"}}}
	duplicate := saved
	duplicate.ID = "duplicate"
	store := &WorkspaceStore{path: filepath.Join(dir, "workspace.json")}
	if err := store.Save(Workspace{Version: 1, Active: duplicate.ID, Tabs: []SavedTab{saved, duplicate}}, 1); err != nil {
		t.Fatal(err)
	}
	u := newWorkbench(simulation(t, 120, 40), config)
	defer u.cancel()
	if len(u.tabs) != 1 || !u.isTable() || u.saved.ID != "table1" || u.saved.Buffer.Lines[0] != "WHERE id='2' ORDER BY id" || u.db != nil {
		t.Fatal("table tab did not restore or duplicates remained")
	}
}

func TestLiveForeignKeyIntrospection(t *testing.T) {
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
			data, err := introspectCatalog(ctx, profile)
			if err != nil {
				t.Fatal(err)
			}
			if data.RelationError != "" {
				t.Fatal(data.RelationError)
			}
			if name == "PostgreSQL · autopilot (IAM)" && len(data.ForeignKeys) == 0 {
				t.Fatal("PostgreSQL returned no declared FKs")
			}
			for _, fk := range data.ForeignKeys {
				if len(fk.Columns) == 0 || !profile.schemaEnabled(fk.Source.Schema) || !profile.schemaEnabled(fk.Target.Schema) {
					t.Fatal("incomplete or disabled FK")
				}
			}
			t.Logf("%d tables/views, %d foreign keys", len(data.Tables), len(data.ForeignKeys))
		})
	}
}
