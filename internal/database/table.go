package database

import (
	"fmt"
	"strings"
)

func SameTable(a, b TableName, driver string) bool {
	return a.Schema == b.Schema && a.Name == b.Name && (driver != "snowflake" || a.Database == b.Database)
}
func TableQuery(table TableName, driver, filter string) (string, error) {
	filter = strings.TrimSpace(filter)
	words := sqlTopLevelWords(filter)
	if len(words) > 0 {
		if words[0] != "WHERE" && !(len(words) > 1 && words[0] == "ORDER" && words[1] == "BY") {
			return "", fmt.Errorf("table tabs accept only WHERE and ORDER BY clauses; use a query tab for full SQL")
		}
		for _, word := range words {
			switch word {
			case "SELECT", "FROM", "JOIN", "UNION", "INTERSECT", "EXCEPT", "GROUP", "HAVING", "LIMIT", "OFFSET", "FETCH", "RETURNING", "FOR", "INTO", "WINDOW":
				return "", fmt.Errorf("%s belongs in a query tab; table tabs accept WHERE and ORDER BY", word)
			}
		}
	}
	base := strings.TrimSuffix(table.SelectSQL(driver), ";")
	query := base + "\n" + filter
	if postgresStatementCount(query, true) != 1 {
		return "", fmt.Errorf("a table tab can run only one SELECT; use a query tab for other SQL")
	}

	return query + "\n", nil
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
