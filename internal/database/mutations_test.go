package database

import (
	"context"
	"strings"
	"testing"

	appconfig "datavim/internal/config"
	"datavim/internal/testutil"
)

func TestDemoTableMutationsAndPrimaryKeyGuard(t *testing.T) {
	ctx := context.Background()
	profile := appconfig.Profile{"driver": "demo"}
	db, err := testConnectDatabase(ctx, profile, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	table := TableName{Schema: "main", Name: "demo"}
	keys, columns, err := tableEditMetadata(ctx, db, []TableName{table}, nil)
	if err != nil || len(keys) != 1 || len(columns) != 3 {
		t.Fatalf("metadata: %+v %v", keys, err)
	}
	malicious := "a' ; DROP TABLE demo; --\n雪"
	mutation := TableMutation{Kind: "update", Table: table, PrimaryKey: keys[0].Columns, Original: map[string]Cell{"id": FormatCell("1")}, Changes: []CellChange{{Name: "name", Value: &malicious}}}
	if err = db.Mutate(ctx, mutation); err != nil {
		t.Fatal(err)
	}
	var got string
	if err = db.sql.QueryRow("SELECT name FROM demo WHERE id=1").Scan(&got); err != nil || got != malicious {
		t.Fatalf("value not bound exactly: %q %v", got, err)
	}
	mutation.Changes = []CellChange{{Name: "name", Value: testutil.ValuePtr("")}}
	if err = db.Mutate(ctx, mutation); err != nil {
		t.Fatal(err)
	}
	var isNull int
	if err = db.sql.QueryRow("SELECT name IS NULL FROM demo WHERE id=1").Scan(&isNull); err != nil || isNull != 0 {
		t.Fatal("empty text became NULL")
	}
	mutation.Changes = []CellChange{{Name: "name", Value: nil}}
	if err = db.Mutate(ctx, mutation); err != nil {
		t.Fatal(err)
	}
	if err = db.sql.QueryRow("SELECT name IS NULL FROM demo WHERE id=1").Scan(&isNull); err != nil || isNull != 1 {
		t.Fatal("NULL did not persist")
	}
	insert := TableMutation{Kind: "insert", Table: table, PrimaryKey: keys[0].Columns, Changes: []CellChange{{Name: "name", Value: testutil.ValuePtr("inserted")}}}
	if err = db.Mutate(ctx, insert); err != nil {
		t.Fatal(err)
	}
	var id int
	if err = db.sql.QueryRow("SELECT id FROM demo WHERE name='inserted'").Scan(&id); err != nil || id != 10001 {
		t.Fatalf("server-generated default: %d %v", id, err)
	}
	del := TableMutation{Kind: "delete", Table: table, PrimaryKey: keys[0].Columns, Original: map[string]Cell{"id": FormatCell(id)}}
	if err = db.Mutate(ctx, del); err != nil {
		t.Fatal(err)
	}
	if err = db.Mutate(ctx, del); err == nil || !strings.Contains(err.Error(), "0 rows") {
		t.Fatal("missing row silently accepted")
	}
	if _, err = db.sql.Exec("CREATE TABLE no_key(id INTEGER,name TEXT); INSERT INTO no_key VALUES(1,'x')"); err != nil {
		t.Fatal(err)
	}
	bad := TableMutation{Kind: "update", Table: TableName{Schema: "main", Name: "no_key"}, PrimaryKey: []string{"id"}, Original: map[string]Cell{"id": FormatCell("1")}, Changes: []CellChange{{Name: "name", Value: testutil.ValuePtr("changed")}}}
	if err = db.Mutate(ctx, bad); err == nil || !strings.Contains(err.Error(), "no primary key") {
		t.Fatal("table without PK allowed editing")
	}
}
func TestMutationIncludesEveryOriginalPrimaryKeyColumn(t *testing.T) {
	m := TableMutation{Kind: "update", Table: TableName{Schema: "public", Name: "items"}, PrimaryKey: []string{"tenant_id", "id"}, Original: map[string]Cell{"tenant_id": FormatCell("t'1"), "id": FormatCell("old")}, Changes: []CellChange{{Name: "id", Value: testutil.ValuePtr("new")}}}
	query, params, err := mutationSQL(m, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if query != `UPDATE "public"."items" SET "id" = $1 WHERE "tenant_id" = $2 AND "id" = $3` || string(params[0]) != "new" || string(params[1]) != "t'1" || string(params[2]) != "old" {
		t.Fatal("update did not use original complete PK")
	}
	delete(m.Original, "tenant_id")
	if _, _, err = mutationSQL(m, "postgresql"); err == nil {
		t.Fatal("partial PK allowed")
	}
}

func TestBatchMutationsCommitAndRollbackTogether(t *testing.T) {
	ctx := context.Background()
	db, err := testConnectDatabase(ctx, appconfig.Profile{"driver": "demo"}, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	table := TableName{Schema: "main", Name: "demo"}
	update := TableMutation{Kind: "update", Table: table, PrimaryKey: []string{"id"}, Original: map[string]Cell{"id": FormatCell(1)}, Changes: []CellChange{{Name: "name", Value: testutil.ValuePtr("batch value")}}}
	insert := TableMutation{Kind: "insert", Table: table, PrimaryKey: []string{"id"}, Changes: []CellChange{{Name: "id", Value: testutil.ValuePtr("20000")}, {Name: "name", Value: testutil.ValuePtr("new row")}}}
	del := TableMutation{Kind: "delete", Table: table, PrimaryKey: []string{"id"}, Original: map[string]Cell{"id": FormatCell(2)}}
	var before string
	if err = db.sql.QueryRow("SELECT name FROM demo WHERE id=1").Scan(&before); err != nil {
		t.Fatal(err)
	}
	bad := insert
	bad.Changes = []CellChange{{Name: "id", Value: testutil.ValuePtr("1")}}
	if err = db.MutateBatch(ctx, []TableMutation{update, del, insert, bad}); err == nil {
		t.Fatal("duplicate PK batch succeeded")
	}
	var name string
	var count int
	db.sql.QueryRow("SELECT name FROM demo WHERE id=1").Scan(&name)
	if name != before {
		t.Fatal("failed batch leaked UPDATE")
	}
	db.sql.QueryRow("SELECT COUNT(*) FROM demo WHERE id=2").Scan(&count)
	if count != 1 {
		t.Fatal("failed batch leaked DELETE")
	}
	db.sql.QueryRow("SELECT COUNT(*) FROM demo WHERE id=20000").Scan(&count)
	if count != 0 {
		t.Fatal("failed batch leaked INSERT")
	}
	if err = db.MutateBatch(ctx, []TableMutation{update, del, insert}); err != nil {
		t.Fatal(err)
	}
	db.sql.QueryRow("SELECT name FROM demo WHERE id=1").Scan(&name)
	if name != "batch value" {
		t.Fatal("UPDATE missing")
	}
	db.sql.QueryRow("SELECT COUNT(*) FROM demo WHERE id=2").Scan(&count)
	if count != 0 {
		t.Fatal("DELETE missing")
	}
	db.sql.QueryRow("SELECT COUNT(*) FROM demo WHERE id=20000").Scan(&count)
	if count != 1 {
		t.Fatal("INSERT missing")
	}
}
