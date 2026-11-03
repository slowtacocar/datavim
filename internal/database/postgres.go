package database

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	appconfig "datavim/internal/config"
)

// Parse final connection settings together so libpq service files, .pgpass and
// TLS configuration are resolved for the selected host/user/database.
func postgresConfig(p appconfig.Profile) (*pgx.ConnConfig, error) {
	dsn := p.Str("dsn")
	settings := map[string]string{}
	for _, key := range []string{"host", "port", "dbname", "user", "password", "sslmode", "sslrootcert", "options", "service", "passfile"} {
		if value := p.Str(key); value != "" {
			settings[key] = value
		}
	}
	if p.Str("auth") == "iam" {
		settings["sslmode"] = "require"
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return nil, err
		}
		query := parsed.Query()
		for key, value := range settings {
			query.Set(key, value)
		}
		parsed.RawQuery = query.Encode()
		dsn = parsed.String()
	} else {
		for key, value := range settings {
			value = strings.ReplaceAll(value, "\\", "\\\\")
			value = strings.ReplaceAll(value, "'", "\\'")
			dsn += " " + key + "='" + value + "'"
		}
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnectTimeout = 15 * time.Second
	return cfg, nil
}

func (d *Database) connectPostgres(ctx context.Context, p appconfig.Profile) error {
	cfg, err := postgresConfig(p)
	if err != nil {
		return err
	}
	if p.Str("auth") == "iam" {
		token, e := iamToken(ctx, p, cfg)
		if e != nil {
			return e
		}
		cfg.Password = token
	}
	d.pg, err = pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	return nil
}
