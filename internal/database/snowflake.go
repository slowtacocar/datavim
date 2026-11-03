package database

import (
	"context"
	"crypto/rsa"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	sf "github.com/snowflakedb/gosnowflake/v2"
	"golang.org/x/crypto/ssh"

	appconfig "datavim/internal/config"
)

func snowflakeOptions(p appconfig.Profile) (appconfig.Profile, error) {
	options := appconfig.Profile{}
	if name := p.Str("connection_name"); name != "" {
		path := p.Str("connections_file_path")
		if path == "" {
			path = appconfig.SnowflakePath()
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		var profiles map[string]appconfig.Profile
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
	return options.Expanded()
}

func (d *Database) connectSnowflake(ctx context.Context, p appconfig.Profile) error {
	var err error
	options, e := snowflakeOptions(p)
	if e != nil {
		return e
	}

	cfg := &sf.Config{
		Account: options.Str("account"), User: options.Str("user"), Password: options.Str("password"),
		Database: options.Str("database"), Schema: options.Str("schema"), Warehouse: options.Str("warehouse"),
		Role: options.Str("role"), Token: options.Str("token"),
		LoginTimeout: 30 * time.Second, RequestTimeout: 60 * time.Second,
		Application: "datavim", Tracing: "off",
	}
	switch strings.ToLower(options.Str("authenticator")) {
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
		return fmt.Errorf("unsupported Snowflake authenticator %q", options.Str("authenticator"))
	}
	if keyfile := options.Str("private_key_file"); keyfile != "" {
		data, e := os.ReadFile(keyfile)
		if e != nil {
			return e
		}
		var key any
		if password := options.Str("private_key_file_pwd"); password != "" {
			key, e = ssh.ParseRawPrivateKeyWithPassphrase(data, []byte(password))
		} else {
			key, e = ssh.ParseRawPrivateKey(data)
		}
		if e != nil {
			return fmt.Errorf("cannot parse Snowflake private key: %w", e)
		}
		var ok bool
		cfg.PrivateKey, ok = key.(*rsa.PrivateKey)
		if !ok {
			return errors.New("Snowflake requires an RSA private key")
		}
		cfg.Authenticator = sf.AuthTypeJwt
	}
	prefetch := "1"
	cfg.Params = map[string]*string{"client_prefetch_threads": &prefetch}
	dsn, e := sf.DSN(cfg)
	if e != nil {
		return e
	}
	d.sql, err = sql.Open("snowflake", dsn)
	if err != nil {
		return err
	}
	d.sql.SetMaxOpenConns(1)
	if err = d.sql.PingContext(ctx); err != nil {
		d.sql.Close()
		return err
	}

	return nil
}
