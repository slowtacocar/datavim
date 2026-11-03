package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type Profile map[string]any

var environmentReference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z_0-9]*)\}`)

func (p Profile) Str(k string) string {
	if v, ok := p[k]; ok {
		return fmt.Sprint(v)
	}
	return ""
}
func (p Profile) integer(k string, fallback int) int {
	v, e := strconv.Atoi(p.Str(k))
	if e != nil {
		return fallback
	}
	return v
}

// An empty list enables all visible schemas for this connection.
func (p Profile) Schemas() []string {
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
func (p Profile) SchemaEnabled(schema string) bool {
	schemas := p.Schemas()
	if len(schemas) == 0 {
		return true
	}
	for _, enabled := range schemas {
		if enabled == schema || p.Str("driver") == "snowflake" && strings.EqualFold(enabled, schema) {
			return true
		}
	}
	return false
}

func (p Profile) Expanded() (Profile, error) {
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

func ProfileDetail(p Profile) string {
	switch p.Str("driver") {
	case "postgres", "postgresql":
		auth := p.Str("auth")
		if auth == "iam" {
			auth = "AWS IAM"
		}
		return strings.TrimSpace("PostgreSQL · " + auth + " · " + p.Str("host") + " / " + p.Str("dbname"))
	case "snowflake":
		return "Snowflake · saved profile: " + p.Str("connection_name")
	default:
		return "Unsupported connection · " + p.Str("driver")
	}
}
