package database

import (
	"context"
	"database/sql"
	"time"

	"github.com/jackc/pgx/v5"

	appconfig "datavim/internal/config"
)

// Connector creates an independent database session for one tab.
type Connector func(context.Context, appconfig.Profile, int) (*Database, error)

// Database owns a PostgreSQL or database/sql connection. Operations on one
// session are serialized by the caller; separate tabs use separate sessions.
type Database struct {
	driver  string
	profile appconfig.Profile
	pg      *pgx.Conn
	sql     *sql.DB
	limit   int
}

// NewSQL wraps an owned database/sql session. Closing Database closes session.
func NewSQL(driver string, profile appconfig.Profile, session *sql.DB, limit int) *Database {
	return &Database{driver: driver, profile: profile, sql: session, limit: limit}
}
func (d *Database) Profile() appconfig.Profile { return d.profile }

func (d *Database) Close() {
	if d.pg != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		d.pg.Close(ctx)
	}
	if d.sql != nil {
		d.sql.Close()
	}
}

// Execute returns one bounded page for callers that do not need interactive paging.
func (d *Database) Execute(ctx context.Context, query string) (*Result, error) {
	pager, view, err := d.StartQuery(ctx, query, d.limit)
	if err != nil {
		return nil, err
	}
	defer pager.Close()
	view.Result.Truncated = view.Next
	return view.Result, nil
}
