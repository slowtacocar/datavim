package database

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	appconfig "datavim/internal/config"
	"datavim/internal/testutil"
)

func TestSavedAdditionalConnections(t *testing.T) {
	if os.Getenv("DATAVIM_CONNECTION_TESTS") == "" {
		t.Skip("set DATAVIM_CONNECTION_TESTS=1")
	}
	c, err := appconfig.Load(appconfig.Path(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"PostgreSQL · localhost:5432", "PostgreSQL · WMS", "PostgreSQL · CXP", "PostgreSQL · staging"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			db, err := testConnectDatabase(ctx, c.Connections[name], 200)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			r, err := db.Execute(ctx, "SELECT 1")
			if err != nil || r.Rows[0][0].Text != "1" {
				t.Fatalf("connection verification failed: %v", err)
			}
		})
	}
}
func TestLocalPostgresEditing(t *testing.T) {
	if os.Getenv("DATAVIM_LOCAL_WRITE_TESTS") == "" {
		t.Skip("set DATAVIM_LOCAL_WRITE_TESTS=1; writes only to an isolated local schema")
	}
	c, err := appconfig.Load(appconfig.Path(), false)
	if err != nil {
		t.Fatal(err)
	}
	profile := c.Connections["PostgreSQL · localhost:5432"]
	if profile.Str("host") != "localhost" {
		t.Fatal("local write test requires localhost profile")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := testConnectDatabase(ctx, profile, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("dvim_edit_test_%d", time.Now().UnixNano())
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := db.pg.Exec(cleanup, "DROP SCHEMA IF EXISTS "+QuoteIdentifier(schema)+" CASCADE"); err != nil {
			t.Error("local test cleanup:", err)
		}
	}()
	table := TableName{Schema: schema, Name: "items"}
	target := QuoteIdentifier(schema) + `."items"`
	if _, err = db.pg.Exec(ctx, "CREATE SCHEMA "+QuoteIdentifier(schema)+"; CREATE TABLE "+target+" (tenant_id text NOT NULL,id text NOT NULL,name text NOT NULL DEFAULT 'default',computed text GENERATED ALWAYS AS (name || '_computed') STORED,PRIMARY KEY(tenant_id,id)); INSERT INTO "+target+"(tenant_id,id) VALUES('t1','same'),('t2','same')"); err != nil {
		t.Fatal(err)
	}
	m := TableMutation{Kind: "update", Table: table, PrimaryKey: []string{"tenant_id", "id"}, Original: map[string]Cell{"tenant_id": FormatCell("t1"), "id": FormatCell("same")}, Changes: []CellChange{{Name: "name", Value: testutil.ValuePtr("bound ' 雪")}}}

	batchDelete := TableMutation{Kind: "delete", Table: table, PrimaryKey: m.PrimaryKey, Original: map[string]Cell{"tenant_id": FormatCell("t2"), "id": FormatCell("same")}}
	duplicate := TableMutation{Kind: "insert", Table: table, PrimaryKey: m.PrimaryKey, Changes: []CellChange{{Name: "tenant_id", Value: testutil.ValuePtr("t1")}, {Name: "id", Value: testutil.ValuePtr("same")}}}
	if err = db.MutateBatch(ctx, []TableMutation{m, batchDelete, duplicate}); err == nil {
		t.Fatal("batch with duplicate key committed")
	}
	var untouched string
	if err = db.pg.QueryRow(ctx, "SELECT name FROM "+target+" WHERE tenant_id='t1'").Scan(&untouched); err != nil || untouched != "default" {
		t.Fatal("failed batch leaked update", err)
	}
	if err = db.pg.QueryRow(ctx, "SELECT name FROM "+target+" WHERE tenant_id='t2'").Scan(&untouched); err != nil || untouched != "default" {
		t.Fatal("failed batch leaked deletion", err)
	}
	transient := duplicate
	transient.Changes = []CellChange{{Name: "tenant_id", Value: testutil.ValuePtr("temporary")}, {Name: "id", Value: testutil.ValuePtr("batch")}}
	removeTransient := TableMutation{Kind: "delete", Table: table, PrimaryKey: m.PrimaryKey, Original: map[string]Cell{"tenant_id": FormatCell("temporary"), "id": FormatCell("batch")}}
	if err = db.MutateBatch(ctx, []TableMutation{m, transient, removeTransient}); err != nil {
		t.Fatal("valid batch failed", err)
	}
	var name string
	if err = db.pg.QueryRow(ctx, "SELECT name FROM "+target+" WHERE tenant_id='t2'").Scan(&name); err != nil || name != "default" {
		t.Fatal("composite PK update changed another row")
	}
	m.Changes = []CellChange{{Name: "id", Value: testutil.ValuePtr("renamed")}}
	if err = db.Mutate(ctx, m); err != nil {
		t.Fatal(err)
	}
	m.Original["id"] = FormatCell("renamed")
	m.Kind = "delete"
	m.Changes = nil
	if err = db.Mutate(ctx, m); err != nil {
		t.Fatal(err)
	}
	m.Kind = "insert"
	m.Changes = []CellChange{{Name: "tenant_id", Value: testutil.ValuePtr("t3")}, {Name: "id", Value: testutil.ValuePtr("new")}}
	if err = db.Mutate(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err = db.pg.Exec(ctx, "ALTER TABLE "+target+" DROP CONSTRAINT items_pkey"); err != nil {
		t.Fatal(err)
	}
	m.Kind = "update"
	m.Original = map[string]Cell{"tenant_id": FormatCell("t2"), "id": FormatCell("same")}
	m.Changes = []CellChange{{Name: "name", Value: testutil.ValuePtr("must not apply")}}
	if err = db.Mutate(ctx, m); err == nil || !strings.Contains(err.Error(), "no primary key") {
		t.Fatalf("removed PK did not disable edits: %v", err)
	}
}
