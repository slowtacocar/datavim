package database

import (
	"context"
	"fmt"

	appconfig "datavim/internal/config"
)

// Connect opens an independent session using a saved connection profile.
func Connect(ctx context.Context, profile appconfig.Profile, limit int) (*Database, error) {
	p, err := profile.Expanded()
	if err != nil {
		return nil, err
	}
	d := &Database{driver: p.Str("driver"), profile: profile, limit: limit}
	switch d.driver {
	case "postgres", "postgresql":
		err = d.connectPostgres(ctx, p)
	case "snowflake":
		err = d.connectSnowflake(ctx, p)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", d.driver)
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}
