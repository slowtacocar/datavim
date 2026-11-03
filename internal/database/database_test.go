package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appconfig "datavim/internal/config"
)

func TestDemoQueriesAndErrorRecovery(t *testing.T) {
	ctx := context.Background()
	db, err := testConnectDatabase(ctx, appconfig.Profile{"driver": "demo"}, 7)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r, err := db.Execute(ctx, "SELECT * FROM demo;")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 7 || !r.Truncated || len(r.Columns) != 3 {
		t.Fatalf("unexpected result: %+v", r)
	}
	if _, err = db.Execute(ctx, "SELECT missing FROM demo;"); err == nil {
		t.Fatal("invalid SQL accepted")
	}
	r, err = db.Execute(ctx, "SELECT NULL AS n, 'café 雪' AS text;")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Rows[0][0].Null || r.Rows[0][1].Text != "café 雪" {
		t.Fatal("wrong cell values")
	}
}
func TestLiveDatabases(t *testing.T) {
	if os.Getenv("DATAVIM_LIVE_TESTS") == "" {
		t.Skip("set DATAVIM_LIVE_TESTS=1 for saved connection integration checks")
	}
	config, err := appconfig.Load(appconfig.Path(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range config.Names() {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			db, err := testConnectDatabase(ctx, config.Connections[name], 10)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			r, err := db.Execute(ctx, "SELECT 42 AS answer;")
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Rows) != 1 || r.Rows[0][0].Text != "42" {
				t.Fatalf("unexpected result: %v", r)
			}
			r, err = db.Execute(ctx, "SELECT 1 AS first; SELECT 43 AS final;")
			if err != nil {
				t.Fatal(err)
			}
			if r.Rows[0][0].Text != "43" {
				t.Fatalf("expected final result set, got %+v", r)
			}
			if db.pg != nil {
				r, err = db.Execute(ctx, "SHOW default_transaction_read_only;")
				if err != nil || strings.Contains(config.Connections[name].Str("options"), "default_transaction_read_only=on") && r.Rows[0][0].Text != "on" {
					t.Fatalf("production read-only default lost: %+v %v", r, err)
				}
				cancelCtx, stop := context.WithTimeout(ctx, 20*time.Millisecond)
				_, err = db.Execute(cancelCtx, "SELECT pg_sleep(1);")
				stop()
				if err == nil {
					t.Fatal("query cancellation did not stop execution")
				}
				r, err = db.Execute(ctx, "SELECT 44 AS after_cancel;")
				if err != nil || r.Rows[0][0].Text != "44" {
					t.Fatalf("reconnect after cancellation failed: %v", err)
				}
			}
		})
	}
}

func TestPostgresPassfileAndURLOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pgpass")
	if err := os.WriteFile(path, []byte("db.example:5432:test:bob:local-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGPASSFILE", path)
	for _, dsn := range []string{"", "postgresql://original@localhost/previous"} {
		cfg, err := postgresConfig(appconfig.Profile{"dsn": dsn, "host": "db.example", "port": 5432, "dbname": "test", "user": "bob", "sslmode": "disable"})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Host != "db.example" || cfg.Database != "test" || cfg.User != "bob" || cfg.Password != "local-secret" {
			t.Fatal("final host settings were not used to load .pgpass")
		}
	}
}
