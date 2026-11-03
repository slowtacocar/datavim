package main

// SQLite is a test fixture only; it is not linked into dvim.
import (
	"context"
	"database/sql"
	_ "github.com/mattn/go-sqlite3"
)

func init() {
	connectDatabase = func(ctx context.Context, profile Profile, limit int) (*Database, error) {
		if profile.str("driver") != "demo" {
			return connectConfiguredDatabase(ctx, profile, limit)
		}
		d := &Database{driver: "demo", profile: profile, limit: limit}
		var err error
		d.sql, err = sql.Open("sqlite3", ":memory:")
		if err != nil {
			return nil, err
		}
		d.sql.SetMaxOpenConns(1)
		_, err = d.sql.ExecContext(ctx, `CREATE TABLE demo(id INTEGER PRIMARY KEY, name TEXT, engine TEXT); WITH RECURSIVE numbers(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM numbers WHERE i<10000) INSERT INTO demo SELECT i, 'Example row ' || i, 'PostgreSQL / Snowflake' FROM numbers;`)
		if err != nil {
			d.sql.Close()
			return nil, err
		}
		return d, nil
	}
}
