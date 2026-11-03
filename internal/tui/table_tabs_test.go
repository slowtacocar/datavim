package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
	"datavim/internal/testutil"
	"datavim/internal/workspace"
)

func TestTableQueryClauses(t *testing.T) {
	table := database.TableName{Schema: "public", Name: "order"}
	for _, filter := range []string{"", "WHERE id = E'quote''; UNION SELECT \\\\x' ORDER BY id", "-- filter\nORDER BY id DESC", `WHERE id IN (SELECT id FROM other) ORDER BY id`, "WHERE id = $$FROM; SELECT$$"} {
		query, err := database.TableQuery(table, "postgresql", filter)
		if err != nil || !strings.HasPrefix(query, `SELECT * FROM "public"."order"`) {
			t.Fatalf("%q: %s %v", filter, query, err)
		}
	}
	for _, filter := range []string{"SELECT id FROM other", "FROM other", "WHERE true UNION SELECT id FROM other", "WHERE true; SELECT * FROM other", "WHERE true; DELETE FROM other", "WHERE true GROUP BY id", "WHERE true LIMIT 10"} {
		if _, err := database.TableQuery(table, "postgresql", filter); err == nil {
			t.Errorf("accepted query-changing filter: %q", filter)
		}
	}
}

func TestForeignKeyNavigationPredicates(t *testing.T) {
	parent := database.TableName{Database: "db", Schema: "public", Name: "order"}
	child := database.TableName{Database: "db", Schema: "public", Name: "order_item"}
	fk := database.ForeignKey{Name: "order_item_order_fk", Source: child, Target: parent, Columns: []database.ForeignKeyColumn{{Source: "tenant_id", Target: "tenant_id"}, {Source: "order_id", Target: "id"}}}
	value := "asdf'\\\n; DROP TABLE x;--"
	choices, err := relationChoices(parent, "id", []string{"id", "tenant_id"}, []database.Cell{database.FormatCell(value), database.FormatCell("tenant")}, []database.ForeignKey{fk}, "postgresql")
	if err != nil || len(choices) != 1 {
		t.Fatalf("inbound relation: %+v %v", choices, err)
	}
	choice := choices[0]
	if choice.Table != child || !strings.Contains(choice.Filter, `"tenant_id" = E'tenant' AND "order_id" = E'asdf''`) {
		t.Fatal(choice.Filter)
	}
	if _, err := database.TableQuery(choice.Table, "postgresql", choice.Filter); err != nil {
		t.Fatalf("escaped key changed query structure: %v", err)
	}
	choices, err = relationChoices(child, "order_id", []string{"order_id", "tenant_id"}, []database.Cell{database.FormatCell("asdf"), database.FormatCell("tenant")}, []database.ForeignKey{fk}, "postgresql")
	if err != nil || len(choices) != 1 || choices[0].Table != parent || choices[0].Filter != `WHERE "tenant_id" = E'tenant' AND "id" = E'asdf'` {
		t.Fatalf("outbound relation: %+v %v", choices, err)
	}
	choices, err = relationChoices(parent, "id", []string{"id", "tenant_id"}, []database.Cell{database.FormatCell(nil), database.FormatCell("tenant")}, []database.ForeignKey{fk}, "postgresql")
	if len(choices) != 0 || err == nil {
		t.Fatal("NULL key generated a link")
	}
	choices, _ = relationChoices(parent, "name", []string{"id", "tenant_id", "name"}, []database.Cell{database.FormatCell("x"), database.FormatCell("t"), database.FormatCell("label")}, []database.ForeignKey{fk}, "postgresql")
	if len(choices) != 0 {
		t.Fatal("non-key column generated a link")
	}
}

func TestUITableTabSingletonFilterAndRelations(t *testing.T) {
	u, screen, _ := startTestUI(t)
	table := database.TableName{Schema: "main", Name: "demo", Kind: "table"}
	u.post(func() {
		u.closeDialog()
		u.catalogs.Fetch = func(context.Context, appconfig.Profile) (database.CatalogData, error) {
			return database.CatalogData{Tables: []database.TableName{table}, ForeignKeys: []database.ForeignKey{{Name: "self_fk", Source: table, Target: table, Columns: []database.ForeignKeyColumn{{Source: "id", Target: "id"}}}}}, nil
		}
		u.openTableTab("Demo", table, nil)
	})
	waitUI(t, u, func() bool { return u.isTable() && u.editor.Ready() && !u.busy && u.pager != nil && u.table.HasFocus() })
	tab := u.workspaceTab
	u.post(func() {
		filter := `WHERE id = '2' ORDER BY id DESC`
		u.openTableTab("Demo", table, &filter)
	})
	waitUI(t, u, func() bool {
		return !tab.busy && tab.table.result != nil && len(tab.table.result.Rows) == 1 && tab.table.result.Rows[0][0].Text == "2"
	})
	u.post(func() { u.openTableTab("Demo", table, nil) })
	waitUI(t, u, func() bool {
		return len(u.tabs) == 2 && u.workspaceTab == tab && strings.Contains(strings.Join(tab.saved.Buffer.Lines, "\n"), "ORDER BY")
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
	waitUI(t, u, func() bool { return len(u.tabs) == 2 && u.workspaceTab == tab && len(tab.table.result.Rows) == 1 })

	screen.InjectKey(tcell.KeyCtrlSpace, 0, 0)
	waitUI(t, u, func() bool { return u.tablePicker != nil && u.tablePicker.list.GetItemCount() == 1 })
	screen.InjectKey(tcell.KeyEnter, 0, 0)
	waitUI(t, u, func() bool {
		return !u.modal && u.workspaceTab == tab && len(u.tabs) == 2 && strings.Join(tab.saved.Buffer.Lines, "\n") == `WHERE "id" = '2'`
	})

	slow := `WHERE id IN (WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<1000000000) SELECT sum(x) FROM n)`
	u.post(func() { u.openTableTab("Demo", table, &slow) })
	waitUI(t, u, func() bool { return tab.busy })
	u.post(func() { filter := `WHERE id = '3'`; u.openTableTab("Demo", table, &filter) })
	waitUI(t, u, func() bool {
		return !tab.busy && tab.pendingTable == nil && len(tab.table.result.Rows) == 1 && tab.table.result.Rows[0][0].Text == "3"
	})
	if tab != u.workspaceTab {
		t.Fatal("table navigation created a duplicate")
	}
}

func TestTableTabWorkspacePersistenceAndDeduplication(t *testing.T) {
	dir := t.TempDir()
	config, err := appconfig.Load(filepath.Join(dir, "config.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	config.Connections["Demo"] = appconfig.Profile{"driver": "demo"}
	table := database.TableName{Schema: "main", Name: "demo"}
	saved := workspace.SavedTab{ID: "table1", Kind: "table", Table: &table, Connection: "Demo", Buffer: workspace.BufferSnapshot{Lines: []string{"WHERE id='2' ORDER BY id"}}}
	duplicate := saved
	duplicate.ID = "duplicate"
	store := &workspace.WorkspaceStore{Path: filepath.Join(dir, "workspace.json")}
	if err := store.Save(workspace.Workspace{Version: 1, Active: duplicate.ID, Tabs: []workspace.SavedTab{saved, duplicate}}, 1); err != nil {
		t.Fatal(err)
	}
	u := New(testutil.Simulation(t, 120, 40), config)
	defer u.cancel()
	if len(u.tabs) != 1 || !u.isTable() || u.saved.ID != "table1" || u.saved.Buffer.Lines[0] != "WHERE id='2' ORDER BY id" || u.db != nil {
		t.Fatal("table tab did not restore or duplicates remained")
	}
}

func TestLiveForeignKeyIntrospection(t *testing.T) {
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
			profile, _, err := database.CatalogProfile(config.Connections[name])
			if err != nil {
				t.Fatal(err)
			}
			data, err := testIntrospectCatalog(ctx, profile)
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
				if len(fk.Columns) == 0 || !profile.SchemaEnabled(fk.Source.Schema) || !profile.SchemaEnabled(fk.Target.Schema) {
					t.Fatal("incomplete or disabled FK")
				}
			}
			t.Logf("%d tables/views, %d foreign keys", len(data.Tables), len(data.ForeignKeys))
		})
	}
}
