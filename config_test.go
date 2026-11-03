package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileEnvironmentExpansion(t *testing.T) {
	t.Setenv("DATAVIM_TEST_VALUE", "resolved")
	p, err := (Profile{"env": "${DATAVIM_TEST_VALUE}", "literal": "cash$money"}).expanded()
	if err != nil || p.str("env") != "resolved" || p.str("literal") != "cash$money" {
		t.Fatalf("expansion: %v %v", p, err)
	}
	if _, err = (Profile{"env": "${DATAVIM_TEST_MISSING}"}).expanded(); err == nil {
		t.Fatal("missing environment reference accepted")
	}
}
func TestConfigDiscoveryKeepsSecretsInSnowflakeFile(t *testing.T) {
	dir := t.TempDir()
	snow := filepath.Join(dir, "snow")
	os.Mkdir(snow, 0700)
	os.WriteFile(filepath.Join(snow, "connections.toml"), []byte("[default]\naccount='example'\npassword='do-not-copy'\n"), 0600)
	t.Setenv("SNOWFLAKE_HOME", snow)
	path := filepath.Join(dir, "datavim/config.toml")
	c, err := loadConfig(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.Connections["Snowflake · default"].str("connection_name") != "default" {
		t.Fatal("profile not discovered")
	}
	c.Default = "Snowflake · default"
	c.RowLimit = 250
	if err = c.save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "do-not-copy") {
		t.Fatal("credentials copied")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("permissions %v", info.Mode())
	}
	c, err = loadConfig(path, false)
	if err != nil || c.RowLimit != 250 || c.Default != "Snowflake · default" {
		t.Fatal("config did not roundtrip")
	}
}

func TestLegacySettingsMigration(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	oldPath := filepath.Join(dir, "datatui/config.toml")
	if err := os.MkdirAll(filepath.Dir(oldPath), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("default='IAM database'\nrow_limit=250\n[connections.'IAM database']\ndriver='postgresql'\nauth='iam'\naws_profile='root_db'\n")
	if err := os.WriteFile(oldPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig(configPath(), false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Default != "IAM database" || c.RowLimit != 250 || c.Connections[c.Default].str("auth") != "iam" {
		t.Fatal("saved connection settings were not preserved")
	}
	data, err := os.ReadFile(oldPath)
	if err != nil || string(data) != string(original) {
		t.Fatal("original config was modified")
	}
	c.RowLimit = 500
	if err = c.save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadConfig(configPath(), false)
	if err != nil || reloaded.RowLimit != 500 {
		t.Fatal("existing new settings were overridden by legacy config")
	}
}

func TestEnabledSchemasRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	c, err := loadConfig(path, false)
	if err != nil {
		t.Fatal(err)
	}
	c.Connections["Snow"] = Profile{"driver": "snowflake", "enabled_schemas": []string{"adl_dagster_prod", "adl_dagster_dev_bobby"}}
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadConfig(path, false)
	if err != nil {
		t.Fatal(err)
	}
	p := loaded.Connections["Snow"]
	if len(p.schemas()) != 2 || !p.schemaEnabled("ADL_DAGSTER_PROD") || p.schemaEnabled("AIRBYTE_DB_PUBLIC") || p.schemaEnabled("FRAGILE_DB_PUBLIC") {
		t.Fatal("enabled schemas not preserved")
	}
	if !(Profile{}).schemaEnabled("anything") {
		t.Fatal("blank schema list should enable all")
	}
}
