package database

import "strings"

func SameTable(a, b TableName, driver string) bool {
	return a.Schema == b.Schema && a.Name == b.Name && (driver != "snowflake" || a.Database == b.Database)
}
func TableQuery(table TableName, driver, buffer string) string {
	return strings.TrimSuffix(table.SelectSQL(driver), ";") + "\n" + buffer
}

type TableName struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

func QuoteIdentifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func (t TableName) Label(driver string) string {
	if driver == "snowflake" {
		return t.Database + "." + t.Schema + "." + t.Name
	}
	return t.Schema + "." + t.Name
}
func (t TableName) SelectSQL(driver string) string {
	parts := []string{t.Schema, t.Name}
	if driver == "snowflake" {
		parts = append([]string{t.Database}, parts...)
	}
	for i := range parts {
		parts[i] = QuoteIdentifier(parts[i])
	}
	return "SELECT * FROM " + strings.Join(parts, ".") + ";"
}
