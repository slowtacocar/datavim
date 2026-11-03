package testutil

import (
	"context"
	"database/sql"

	_ "github.com/mattn/go-sqlite3"
)

// OpenSQL creates an isolated database for automated tests only.
func OpenSQL(ctx context.Context) (*sql.DB, error) {
	session, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		return nil, err
	}
	session.SetMaxOpenConns(1)
	if _, err = session.ExecContext(ctx, `CREATE TABLE demo(id INTEGER PRIMARY KEY, name TEXT, engine TEXT); WITH RECURSIVE numbers(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM numbers WHERE i<10000) INSERT INTO demo SELECT i, 'Example row ' || i, 'PostgreSQL / Snowflake' FROM numbers;`); err != nil {
		session.Close()
		return nil, err
	}
	return session, nil
}
