package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
)

func TestFuzzyTables(t *testing.T) {
	tables := []database.TableName{{Schema: "public", Name: "subscriptions"}, {Schema: "public", Name: "users"}, {Schema: "users", Name: "other"}, {Schema: "other", Name: "café_雪"}}
	var candidates []tableCandidate
	for _, table := range tables {
		label := table.Label("postgresql")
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
	source := u.workspaceTab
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
		return len(u.tabs) == 2 && u.workspaceTab != source && u.pager != nil && !u.busy && u.editor.Ready()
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

func BenchmarkTablePicker(b *testing.B) {
	candidates := make([]tableCandidate, 34000)
	for i := range candidates {
		name := fmt.Sprintf("fct_subscriptions_%05d", i)
		label := "ADL.ADL_DAGSTER_PROD." + name
		candidates[i] = tableCandidate{table: database.TableName{Database: "ADL", Schema: "ADL_DAGSTER_PROD", Name: name}, label: label, name: []rune(name), qualified: []rune(strings.ToLower(label))}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		matchTables("subs", candidates)
	}
}

func TestTablePickerRefreshPreservesQueryAndSelection(t *testing.T) {
	p := &tablePicker{names: []string{"DB"}, connections: map[string]*pickerConnection{"DB": {name: "DB", driver: "postgresql", profile: appconfig.Profile{}}}, input: tview.NewInputField(), list: tview.NewList(), info: tview.NewTextView(), status: tview.NewTextView()}
	now := time.Now()
	c := database.TableName{Schema: "public", Name: "c"}
	p.update("DB", database.CatalogSnapshot{Revision: 1, FetchedAt: now, Tables: []database.TableName{{Schema: "public", Name: "a"}, {Schema: "public", Name: "b"}, c}})
	p.input.SetText("c")
	p.filter("c")
	p.update("DB", database.CatalogSnapshot{Revision: 2, FetchedAt: now.Add(time.Second), Tables: []database.TableName{c}})
	selected, ok := p.selectedTable()
	if !ok || selected != c || p.input.GetText() != "c" {
		t.Fatal("metadata refresh lost search state")
	}
	p.update("DB", database.CatalogSnapshot{Revision: 1, FetchedAt: now, Tables: nil})
	if p.list.GetItemCount() != 1 {
		t.Fatal("out-of-order refresh replaced fresh metadata")
	}
}

func TestUITablePickerAllConnections(t *testing.T) {
	u, screen, _ := startTestUI(t)
	u.post(func() {
		u.closeDialog()
		u.config.Connections["Other demo"] = appconfig.Profile{"driver": "demo", "enabled_schemas": []string{"main"}}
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
	profile := appconfig.Profile{"driver": "snowflake", "enabled_schemas": []string{"adl_dagster_prod", "adl_dagster_dev_bobby"}}
	p := &tablePicker{names: []string{"PG", "Snow"}, connections: map[string]*pickerConnection{
		"PG":   {name: "PG", driver: "postgresql", profile: appconfig.Profile{}},
		"Snow": {name: "Snow", driver: "snowflake", profile: profile},
	}, input: tview.NewInputField(), list: tview.NewList(), info: tview.NewTextView(), status: tview.NewTextView()}
	now := time.Now()
	p.update("PG", database.CatalogSnapshot{FetchedAt: now, Tables: []database.TableName{{Schema: "public", Name: "users"}}})
	p.update("Snow", database.CatalogSnapshot{FetchedAt: now, Tables: []database.TableName{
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
