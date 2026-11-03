package main

import (
	"context"
	"crypto/rsa"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pelletier/go-toml/v2"
	sf "github.com/snowflakedb/gosnowflake/v2"
	"golang.org/x/crypto/ssh"
)

type Cell struct {
	Text    string
	RawText string // Original value when display escaping changes it; retained for clipboard copying.
	Null    bool
}
type Result struct {
	Columns         []string
	Rows            [][]Cell
	Widths, Offsets []int
	Elapsed         time.Duration
	Truncated       bool
	Affected        int64
	RowOffset       int
}
type Database struct {
	driver  string
	profile Profile
	pg      *pgx.Conn
	sql     *sql.DB
	limit   int
}

var connectDatabase = connectConfiguredDatabase

func connectConfiguredDatabase(ctx context.Context, profile Profile, limit int) (*Database, error) {
	p, err := profile.expanded()
	if err != nil {
		return nil, err
	}
	d := &Database{driver: p.str("driver"), limit: limit, profile: profile}
	switch d.driver {
	case "postgresql", "postgres":
		cfg, err := postgresConfig(p)
		if err != nil {
			return nil, err
		}
		if p.str("auth") == "iam" {
			token, e := iamToken(ctx, p, cfg)
			if e != nil {
				return nil, e
			}
			cfg.Password = token
		}
		d.pg, err = pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			return nil, err
		}
	case "snowflake":
		options, e := snowflakeOptions(p)
		if e != nil {
			return nil, e
		}

		cfg := &sf.Config{Account: options.str("account"), User: options.str("user"), Password: options.str("password"), Database: options.str("database"), Schema: options.str("schema"), Warehouse: options.str("warehouse"), Role: options.str("role"), Token: options.str("token"), LoginTimeout: 30 * time.Second, RequestTimeout: 60 * time.Second, Application: "datavim", Tracing: "off"}
		switch strings.ToLower(options.str("authenticator")) {
		case "", "snowflake":
		case "externalbrowser":
			cfg.Authenticator = sf.AuthTypeExternalBrowser
		case "oauth":
			cfg.Authenticator = sf.AuthTypeOAuth
		case "snowflake_jwt":
			cfg.Authenticator = sf.AuthTypeJwt
		case "programmatic_access_token":
			cfg.Authenticator = sf.AuthTypePat
		default:
			return nil, fmt.Errorf("unsupported Snowflake authenticator %q", options.str("authenticator"))
		}
		if keyfile := options.str("private_key_file"); keyfile != "" {
			data, e := os.ReadFile(keyfile)
			if e != nil {
				return nil, e
			}
			var key any
			if password := options.str("private_key_file_pwd"); password != "" {
				key, e = ssh.ParseRawPrivateKeyWithPassphrase(data, []byte(password))
			} else {
				key, e = ssh.ParseRawPrivateKey(data)
			}
			if e != nil {
				return nil, fmt.Errorf("cannot parse Snowflake private key: %w", e)
			}
			var ok bool
			cfg.PrivateKey, ok = key.(*rsa.PrivateKey)
			if !ok {
				return nil, errors.New("Snowflake requires an RSA private key")
			}
			cfg.Authenticator = sf.AuthTypeJwt
		}
		prefetch := "1"
		cfg.Params = map[string]*string{"client_prefetch_threads": &prefetch}
		dsn, e := sf.DSN(cfg)
		if e != nil {
			return nil, e
		}
		d.sql, err = sql.Open("snowflake", dsn)
		if err != nil {
			return nil, err
		}
		d.sql.SetMaxOpenConns(1)
		if err = d.sql.PingContext(ctx); err != nil {
			d.sql.Close()
			return nil, err
		}

	default:
		return nil, fmt.Errorf("unsupported database driver %q", d.driver)
	}
	return d, nil
}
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

var cellEscaper = strings.NewReplacer("\r", "\\r", "\n", "\\n", "\t", "\\t", "\x1b", "\\x1b")

func formatCell(value any) Cell {
	if value == nil {
		return Cell{Text: "NULL", Null: true}
	}
	switch v := value.(type) {
	case []byte:
		if v == nil {
			return Cell{Text: "NULL", Null: true}
		}
		return formatTextCell(string(v))
	case time.Time:
		return Cell{Text: v.Format(time.RFC3339Nano)}
	default:
		return formatTextCell(fmt.Sprint(v))
	}
}

func formatTextCell(raw string) Cell {
	cell := Cell{Text: cellEscaper.Replace(raw)}
	if cell.Text != raw {
		cell.RawText = raw
	}
	return cell
}

// Parse final connection settings together so libpq service files, .pgpass and
// TLS configuration are resolved for the selected host/user/database.
func postgresConfig(p Profile) (*pgx.ConnConfig, error) {
	dsn := p.str("dsn")
	settings := map[string]string{}
	for _, key := range []string{"host", "port", "dbname", "user", "password", "sslmode", "sslrootcert", "options", "service", "passfile"} {
		if value := p.str(key); value != "" {
			settings[key] = value
		}
	}
	if p.str("auth") == "iam" {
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

func snowflakeOptions(p Profile) (Profile, error) {
	options := Profile{}
	if name := p.str("connection_name"); name != "" {
		path := p.str("connections_file_path")
		if path == "" {
			path = snowflakePath()
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		var profiles map[string]Profile
		if e = toml.Unmarshal(data, &profiles); e != nil {
			return nil, e
		}
		var ok bool
		options, ok = profiles[name]
		if !ok {
			return nil, fmt.Errorf("Snowflake profile %q not found", name)
		}
	}
	for k, v := range p {
		if k != "driver" && k != "connection_name" && k != "connections_file_path" {
			options[k] = v
		}
	}
	return options.expanded()
}
