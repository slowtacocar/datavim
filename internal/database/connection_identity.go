package database

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	appconfig "datavim/internal/config"
)

// Resolve external profile references before hashing, so changing a Snowflake
// role/database or libpq connection settings invalidates its metadata cache.
// Neither credentials nor connection settings are written to the cache.
func CatalogProfile(profile appconfig.Profile) (appconfig.Profile, string, error) {
	p, err := profile.Expanded()
	if err != nil {
		return nil, "", err
	}
	driver := p.Str("driver")
	var identity any = p
	if driver == "snowflake" {
		p, err = snowflakeOptions(p)
		if err != nil {
			return nil, "", err
		}
		p["driver"] = "snowflake"
		identity = p
	} else if driver == "postgres" || driver == "postgresql" {
		cfg, err := postgresConfig(p)
		if err != nil {
			return nil, "", err
		}
		identity = struct {
			Profile                        appconfig.Profile
			Host, Database, User, Password string
			Port                           uint16
			Runtime                        map[string]string
		}{p, cfg.Host, cfg.Database, cfg.User, cfg.Password, cfg.Port, cfg.RuntimeParams}
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return nil, "", err
	}
	return p, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
