package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type Profile map[string]any

var environmentReference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z_0-9]*)\}`)

func (p Profile) str(k string) string {
	if v, ok := p[k]; ok {
		return fmt.Sprint(v)
	}
	return ""
}
func (p Profile) integer(k string, fallback int) int {
	v, e := strconv.Atoi(p.str(k))
	if e != nil {
		return fallback
	}
	return v
}

// An empty list enables all visible schemas for this connection.
func (p Profile) schemas() []string {
	var values []string
	switch v := p["enabled_schemas"].(type) {
	case []string:
		values = v
	case []any:
		for _, item := range v {
			values = append(values, fmt.Sprint(item))
		}
	case string:
		values = strings.Split(v, ",")
	}
	var result []string
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			result = append(result, v)
			seen[v] = true
		}
	}
	return result
}
func (p Profile) schemaEnabled(schema string) bool {
	schemas := p.schemas()
	if len(schemas) == 0 {
		return true
	}
	for _, enabled := range schemas {
		if enabled == schema || p.str("driver") == "snowflake" && strings.EqualFold(enabled, schema) {
			return true
		}
	}
	return false
}

func (p Profile) expanded() (Profile, error) {
	result := Profile{}
	for k, v := range p {
		if s, ok := v.(string); ok {
			var missing string
			v = environmentReference.ReplaceAllStringFunc(s, func(reference string) string {
				name := reference[2 : len(reference)-1]
				value, ok := os.LookupEnv(name)
				if !ok {
					missing = name
				}
				return value
			})
			if missing != "" {
				return nil, fmt.Errorf("environment variable %s is not set", missing)
			}
		}
		result[k] = v
	}
	return result, nil
}

type Config struct {
	Default     string             `toml:"default,omitempty"`
	RowLimit    int                `toml:"row_limit,omitempty"` // Legacy capped Execute helper.
	PageSize    int                `toml:"page_size"`
	NvimConfig  bool               `toml:"nvim_config"`
	Connections map[string]Profile `toml:"connections"`
	path        string
}

func configPath() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "datavim/config.toml")
}
func snowflakePath() string {
	home, _ := os.UserHomeDir()
	dir := os.Getenv("SNOWFLAKE_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".snowflake")
		if _, err := os.Stat(dir); err != nil {
			config, _ := os.UserConfigDir()
			dir = filepath.Join(config, "snowflake")
		}
	}
	return filepath.Join(dir, "connections.toml")
}
func loadConfig(path string, discover bool) (*Config, error) {
	c := &Config{RowLimit: 10000, PageSize: 200, Connections: map[string]Profile{}, path: path}
	data, err := os.ReadFile(path)
	migrated := false
	if os.IsNotExist(err) && path == configPath() {
		dir, _ := os.UserConfigDir()
		data, err = os.ReadFile(filepath.Join(dir, "datatui/config.toml"))
		migrated = err == nil
	}
	if err == nil {
		if err = toml.Unmarshal(data, c); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if c.Connections == nil {
		c.Connections = map[string]Profile{}
	}
	if c.PageSize < 1 {
		c.PageSize = 200
	}
	if c.RowLimit < 1 {
		c.RowLimit = 10000
	}
	if discover {
		path := snowflakePath()
		if data, err := os.ReadFile(path); err == nil {
			var profiles map[string]Profile
			if err = toml.Unmarshal(data, &profiles); err != nil {
				return nil, fmt.Errorf("Snowflake profiles: %w", err)
			}
			for name := range profiles {
				nameInApp := "Snowflake · " + name
				if _, exists := c.Connections[nameInApp]; !exists {
					c.Connections[nameInApp] = Profile{"driver": "snowflake", "connection_name": name, "connections_file_path": path}
				}
			}
		}
	}
	if migrated {
		if err := c.save(); err != nil {
			return nil, fmt.Errorf("migrate saved settings: %w", err)
		}
	}
	return c, nil
}
func (c *Config) names() []string {
	names := make([]string, 0, len(c.Connections))
	for n := range c.Connections {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
func (c *Config) save() error {
	data, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), c.path)
}
func profileDetail(p Profile) string {
	switch p.str("driver") {
	case "postgres", "postgresql":
		auth := p.str("auth")
		if auth == "iam" {
			auth = "AWS IAM"
		}
		return strings.TrimSpace("PostgreSQL · " + auth + " · " + p.str("host") + " / " + p.str("dbname"))
	case "snowflake":
		return "Snowflake · saved profile: " + p.str("connection_name")
	default:
		return "Unsupported connection · " + p.str("driver")
	}
}
