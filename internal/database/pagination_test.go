package database

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"

	appconfig "datavim/internal/config"
)

func TestPagingFetchesOnDemandAndCachesPrevious(t *testing.T) {
	db, err := testConnectDatabase(context.Background(), appconfig.Profile{"driver": "demo"}, 7)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var visits atomic.Int64
	conn, err := db.sql.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = conn.Raw(func(raw any) error {
		return raw.(*sqlite3.SQLiteConn).RegisterFunc("visit", func(n int64) int64 { visits.Add(1); return n }, false)
	})
	conn.Close()
	if err != nil {
		t.Fatal(err)
	}
	p, v, err := db.StartQuery(context.Background(), "SELECT visit(id) FROM demo", 7)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if visits.Load() != 8 || len(v.Result.Rows) != 7 || !v.Next || v.Previous {
		t.Fatalf("initial demand: visits=%d view=%+v", visits.Load(), v)
	}
	dir := p.dir
	info, _ := os.Stat(dir)
	if info.Mode().Perm() != 0700 {
		t.Fatal("cache directory is not private")
	}
	info, _ = os.Stat(p.pagePath(0))
	if info.Mode().Perm() != 0600 {
		t.Fatal("cache page is not private")
	}
	for i := 1; i <= 2; i++ {
		v, err = p.Move(1)
		if err != nil {
			t.Fatal(err)
		}
		if v.Result.RowOffset != i*7 || v.Result.Rows[0][0].Text != fmt.Sprint(i*7+1) {
			t.Fatalf("wrong page: %+v", v)
		}
	}
	n := visits.Load()
	v, err = p.Move(-1)
	if err != nil {
		t.Fatal(err)
	}
	if v.Result.Rows[0][0].Text != "8" || visits.Load() != n {
		t.Fatal("previous page reexecuted query")
	}
	v, err = p.Move(1)
	if err != nil {
		t.Fatal(err)
	}
	if v.Result.Rows[0][0].Text != "15" || visits.Load() != n {
		t.Fatal("cached next page reexecuted query")
	}
	p.Close()
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("cache not removed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err = db.Execute(ctx, "SELECT 42"); err != nil {
		t.Fatal(err)
	}
}

func TestPaginationBoundaries(t *testing.T) {
	db, err := testConnectDatabase(context.Background(), appconfig.Profile{"driver": "demo"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, n := range []int{0, 1, 7, 8, 14, 15} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			p, v, err := db.StartQuery(context.Background(), fmt.Sprintf("SELECT id FROM demo WHERE id<=%d", n), 7)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			count := 0
			for {
				for _, row := range v.Result.Rows {
					count++
					if row[0].Text != fmt.Sprint(count) {
						t.Fatalf("duplicate or skipped row %d: %v", count, row)
					}
				}
				if !v.Next {
					break
				}
				v, err = p.Move(1)
				if err != nil {
					t.Fatal(err)
				}
			}
			if count != n || !v.Complete || v.Loaded != n {
				t.Fatalf("bad end: %d %+v", count, v)
			}
		})
	}
	if _, _, err = db.StartQuery(context.Background(), "SELECT missing FROM demo", 7); err == nil {
		t.Fatal("missing SQL error")
	}
	p, v, err := db.StartQuery(context.Background(), "SELECT 1; SELECT 42", 7)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if v.Result.Rows[0][0].Text != "42" {
		t.Fatal("did not select final result")
	}
}

func TestPaginationCancellationKeepsCache(t *testing.T) {
	db, err := testConnectDatabase(context.Background(), appconfig.Profile{"driver": "demo"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	p, _, err := db.StartQuery(ctx, "SELECT * FROM demo", 10)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	cancel()
	if _, err = p.Move(1); err == nil {
		t.Fatal("canceled fetch succeeded")
	}
	v, err := p.Move(0)
	if err != nil {
		t.Fatal(err)
	}
	if v.Next || v.Complete || len(v.Result.Rows) != 10 {
		t.Fatalf("wrong canceled state: %+v", v)
	}
}

func TestPageReadFailurePreservesCache(t *testing.T) {
	db, err := testConnectDatabase(context.Background(), appconfig.Profile{"driver": "demo"}, 7)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.sql.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = conn.Raw(func(raw any) error {
		return raw.(*sqlite3.SQLiteConn).RegisterFunc("flaky", func(n int64) (int64, error) {
			if n == 10 {
				return 0, fmt.Errorf("test page read failed")
			}
			return n, nil
		}, false)
	})
	conn.Close()
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := db.StartQuery(context.Background(), "SELECT flaky(id) FROM demo", 5)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err = p.Move(1); err == nil {
		t.Fatal("page read error was hidden")
	}
	v, err := p.Move(0)
	if err != nil {
		t.Fatal(err)
	}
	if v.Result.Rows[0][0].Text != "1" || v.Next || v.Complete {
		t.Fatalf("bad cache after error: %+v", v)
	}
	p.Close()
	if _, err = db.Execute(context.Background(), "SELECT 42"); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresStatementCount(t *testing.T) {
	for _, sql := range []string{
		"SELECT 1; SELECT 2; -- tail",
		"SELECT ';', 'it''s; here'; SELECT 2",
		`SELECT E'backslash\'; inside'; SELECT 2`,
		`SELECT "semi;colon"; SELECT 2`,
		"/* a; /*nested;*/ comment*/ SELECT $$semi;colon$$; SELECT $tag$a;b$tag$;",
		"CREATE FUNCTION f() RETURNS int LANGUAGE SQL BEGIN ATOMIC SELECT CASE WHEN true THEN 1 ELSE 2 END; END; SELECT 2",
	} {
		if n := postgresStatementCount(sql, true); n != 2 {
			t.Errorf("count=%d for %s", n, sql)
		}
	}
	if n := postgresStatementCount("SELECT ';';; /* comment */", true); n != 1 {
		t.Fatal(n)
	}
}

func TestLivePagination(t *testing.T) {
	if os.Getenv("DATAVIM_LIVE_TESTS") == "" {
		t.Skip("set DATAVIM_LIVE_TESTS=1")
	}
	c, err := appconfig.Load(appconfig.Path(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range c.Names() {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			db, err := testConnectDatabase(ctx, c.Connections[name], 10)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			query := "SELECT 999; SELECT n FROM generate_series(1,25) AS n"
			if db.driver == "snowflake" {
				query = "SELECT 999; SELECT ROW_NUMBER() OVER(ORDER BY SEQ4()) AS n FROM TABLE(GENERATOR(ROWCOUNT=>25)) ORDER BY n"
			}
			p, v, err := db.StartQuery(ctx, query, 5)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for {
				for _, row := range v.Result.Rows {
					count++
					if row[0].Text != fmt.Sprint(count) {
						t.Fatalf("wrong row %d: %v", count, row)
					}
				}
				if !v.Next {
					break
				}
				v, err = p.Move(1)
				if err != nil {
					t.Fatal(err)
				}
			}
			if count != 25 || !v.Complete {
				t.Fatalf("wrong final page: %+v", v)
			}
			v, err = p.Move(-1)
			if err != nil || v.Result.Rows[0][0].Text != "16" {
				t.Fatalf("cached page failed: %v", err)
			}
			p.Close()
			p, _, err = db.StartQuery(ctx, query, 5)
			if err != nil {
				t.Fatal(err)
			}
			p.Close()
			p, v, err = db.StartQuery(ctx, "SELECT 42", 5)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if v.Result.Rows[0][0].Text != "42" {
				t.Fatal("query after abandoned stream failed")
			}
		})
	}
}
