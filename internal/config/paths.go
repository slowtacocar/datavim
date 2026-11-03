package config

import (
	"os"
	"path/filepath"
)

func Path() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "datavim/config.toml")
}
func SnowflakePath() string {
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
