package database

import (
	"context"
	"fmt"
	"strings"
	"time"

	appconfig "datavim/internal/config"
)

func introspectTables(ctx context.Context, profile appconfig.Profile) ([]TableName, error) {
	db, err := Connect(ctx, profile, 200)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return TableNames(ctx, profile, db)
}
func TableNames(ctx context.Context, profile appconfig.Profile, db *Database) ([]TableName, error) {
	var args []any
	query := `SELECT '' AS catalog, 'main' AS schema, name, type FROM main.sqlite_schema WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name`
	if db.pg != nil {
		query = `SELECT pg_catalog.current_database(), n.nspname, c.relname,
 CASE c.relkind WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' WHEN 'f' THEN 'FOREIGN TABLE' ELSE 'TABLE' END
 FROM pg_catalog.pg_class AS c JOIN pg_catalog.pg_namespace AS n ON n.oid=c.relnamespace
 WHERE c.relkind IN ('r','p','v','m','f') AND n.nspname !~ '^pg_'
 AND n.nspname <> 'information_schema' AND pg_catalog.has_schema_privilege(n.oid,'USAGE')
 AND pg_catalog.has_table_privilege(c.oid,'SELECT')`
		if schemas := profile.Schemas(); len(schemas) > 0 {
			query += ` AND n.nspname = ANY($1::text[])`
			args = append(args, schemas)
		}
		query += ` ORDER BY n.nspname,c.relname`
		rows, err := db.pg.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanTableNames(rows.Next, rows.Scan, rows.Err)
	}
	if db.driver == "snowflake" {
		var database *string
		if err := db.sql.QueryRowContext(ctx, "SELECT CURRENT_DATABASE()").Scan(&database); err != nil {
			return nil, err
		}
		if database == nil || *database == "" {
			return nil, fmt.Errorf("select a database in this Snowflake connection before searching tables")
		}
		query = "SELECT TABLE_CATALOG,TABLE_SCHEMA,TABLE_NAME,TABLE_TYPE FROM " + QuoteIdentifier(*database) + `."INFORMATION_SCHEMA"."TABLES" WHERE TABLE_SCHEMA <> 'INFORMATION_SCHEMA'`
		if schemas := profile.Schemas(); len(schemas) > 0 {
			placeholders := make([]string, len(schemas))
			for i, schema := range schemas {
				placeholders[i] = "?"
				args = append(args, strings.ToUpper(schema))
			}
			query += ` AND UPPER(TABLE_SCHEMA) IN (` + strings.Join(placeholders, ",") + `)`
		}
		query += ` ORDER BY TABLE_SCHEMA,TABLE_NAME`
	}
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables, err := scanTableNames(rows.Next, rows.Scan, rows.Err)
	if err != nil {
		return nil, err
	}
	filtered := tables[:0]
	for _, table := range tables {
		if profile.SchemaEnabled(table.Schema) {
			filtered = append(filtered, table)
		}
	}
	return filtered, nil
}
func scanTableNames(next func() bool, scan func(...any) error, rowsErr func() error) ([]TableName, error) {
	tables := make([]TableName, 0)
	for next() {
		var t TableName
		if err := scan(&t.Database, &t.Schema, &t.Name, &t.Kind); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return tables, rowsErr()
}

type CatalogData struct {
	Tables        []TableName
	ForeignKeys   []ForeignKey
	RelationError string
	PrimaryKeys   []PrimaryKey
	Columns       []ColumnMeta
	EditError     string
}

func introspectCatalog(ctx context.Context, p appconfig.Profile) (CatalogData, error) {
	db, err := Connect(ctx, p, 200)
	if err != nil {
		return CatalogData{}, err
	}
	defer db.Close()
	return ReadCatalog(ctx, p, db)
}
func ReadCatalog(ctx context.Context, p appconfig.Profile, db *Database) (CatalogData, error) {
	tables, err := TableNames(ctx, p, db)
	if err != nil {
		return CatalogData{}, err
	}
	data := CatalogData{Tables: tables}
	editCtx := ctx
	editStop := func() {}
	if db.driver == "snowflake" {
		editCtx, editStop = context.WithTimeout(ctx, 20*time.Second)
	}
	data.PrimaryKeys, data.Columns, err = tableEditMetadata(editCtx, db, tables, nil)
	editStop()
	if err != nil {
		if ctx.Err() != nil {
			return CatalogData{}, ctx.Err()
		}
		data.EditError = err.Error()
	}

	relationCtx := ctx
	stop := func() {}
	if db.driver == "snowflake" {
		relationCtx, stop = context.WithTimeout(ctx, 20*time.Second)
	}
	data.ForeignKeys, err = introspectForeignKeys(relationCtx, db, tables)
	stop()
	if err != nil {
		if ctx.Err() != nil {
			return CatalogData{}, ctx.Err()
		}
		data.RelationError = err.Error()
	}
	return data, nil
}
