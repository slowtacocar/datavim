package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"strings"
	"testing"

	"datavim/internal/testutil"
)

type mutationGuardState struct{ committed, rolledBack bool }
type mutationGuardDriver struct{ state *mutationGuardState }

func (d mutationGuardDriver) Open(string) (driver.Conn, error) {
	return &mutationGuardConn{d.state}, nil
}

type mutationGuardConnector struct{ state *mutationGuardState }

func (c mutationGuardConnector) Connect(context.Context) (driver.Conn, error) {
	return &mutationGuardConn{c.state}, nil
}
func (c mutationGuardConnector) Driver() driver.Driver { return mutationGuardDriver{c.state} }

type mutationGuardConn struct{ state *mutationGuardState }

func (c *mutationGuardConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *mutationGuardConn) Close() error                        { return nil }
func (c *mutationGuardConn) Begin() (driver.Tx, error)           { return mutationGuardTx{c.state}, nil }
func (c *mutationGuardConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return c.Begin()
}
func (c *mutationGuardConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(2), nil
}
func (c *mutationGuardConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.HasPrefix(q, "SHOW PRIMARY") {
		return &mutationGuardRows{columns: []string{"database_name", "schema_name", "table_name", "column_name", "key_sequence"}, values: []driver.Value{"DB", "PUBLIC", "items", "id", int64(1)}}, nil
	}
	return &mutationGuardRows{columns: []string{"TABLE_CATALOG", "TABLE_SCHEMA", "TABLE_NAME", "COLUMN_NAME", "DATA_TYPE", "IS_NULLABLE", "COLUMN_DEFAULT", "IS_IDENTITY"}, values: []driver.Value{"DB", "PUBLIC", "items", "id", "TEXT", "NO", nil, "NO"}}, nil
}

type mutationGuardTx struct{ state *mutationGuardState }

func (t mutationGuardTx) Commit() error   { t.state.committed = true; return nil }
func (t mutationGuardTx) Rollback() error { t.state.rolledBack = true; return nil }

type mutationGuardRows struct {
	columns []string
	values  []driver.Value
	done    bool
}

func (r *mutationGuardRows) Columns() []string { return r.columns }
func (r *mutationGuardRows) Close() error      { return nil }
func (r *mutationGuardRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	copy(dest, r.values)
	r.done = true
	return nil
}
func TestNonUniqueDeclaredKeyRollsBackMultipleRows(t *testing.T) {
	state := &mutationGuardState{}
	sqlDB := sql.OpenDB(mutationGuardConnector{state})
	defer sqlDB.Close()
	db := &Database{driver: "snowflake", sql: sqlDB}
	table := TableName{Database: "DB", Schema: "PUBLIC", Name: "items"}
	m := TableMutation{Kind: "update", Table: table, PrimaryKey: []string{"id"}, Original: map[string]Cell{"id": FormatCell("old")}, Changes: []CellChange{{Name: "id", Value: testutil.ValuePtr("new")}}}
	err := db.Mutate(context.Background(), m)
	if err == nil || !strings.Contains(err.Error(), "2 rows") || state.committed || !state.rolledBack {
		t.Fatalf("multi-row edit not rolled back: %v %+v", err, state)
	}
}
