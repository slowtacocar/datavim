package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Default     string             `toml:"default,omitempty"`
	RowLimit    int                `toml:"row_limit,omitempty"` // Legacy capped Execute helper.
	PageSize    int                `toml:"page_size"`
	NvimConfig  bool               `toml:"nvim_config"`
	Connections map[string]Profile `toml:"connections"`
	path        string
}

func Load(path string, discover bool) (*Config, error) {
	c := &Config{RowLimit: 10000, PageSize: 200, Connections: map[string]Profile{}, path: path}
	data, err := os.ReadFile(path)
	migrated := false
	if os.IsNotExist(err) && path == Path() {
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
		path := SnowflakePath()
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
		if err := c.Save(); err != nil {
			return nil, fmt.Errorf("migrate saved settings: %w", err)
		}
	}
	return c, nil
}
func (c *Config) Names() []string {
	names := make([]string, 0, len(c.Connections))
	for n := range c.Connections {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
func (c *Config) Save() error {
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

func (c *Config) FilePath() string { return c.path }
