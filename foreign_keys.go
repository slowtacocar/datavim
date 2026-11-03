package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ForeignKeyColumn struct {
	Source string `json:"source"`
	Target string `json:"target"`
}
type ForeignKey struct {
	Name    string             `json:"name"`
	Source  TableName          `json:"source"`
	Target  TableName          `json:"target"`
	Columns []ForeignKeyColumn `json:"columns"`
}
type CatalogData struct {
	Tables        []TableName
	ForeignKeys   []ForeignKey
	RelationError string
	PrimaryKeys   []PrimaryKey
	Columns       []ColumnMeta
	EditError     string
}

func introspectCatalog(ctx context.Context, p Profile) (CatalogData, error) {
	db, err := connectDatabase(ctx, p, 200)
	if err != nil {
		return CatalogData{}, err
	}
	defer db.Close()
	tables, err := introspectTableNames(ctx, p, db)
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
func relationTableKey(t TableName) string { return t.Database + "\x00" + t.Schema + "\x00" + t.Name }
func introspectForeignKeys(ctx context.Context, db *Database, tables []TableName) ([]ForeignKey, error) {
	visible := map[string]bool{}
	for _, t := range tables {
		visible[relationTableKey(t)] = true
	}
	var result []ForeignKey
	if db.pg != nil {
		rows, err := db.pg.Query(ctx, `SELECT k.oid::text,k.conname,pg_catalog.current_database(),sn.nspname,sc.relname,tn.nspname,tc.relname,sa.attname,ta.attname
 FROM pg_catalog.pg_constraint k
 JOIN pg_catalog.pg_class sc ON sc.oid=k.conrelid JOIN pg_catalog.pg_namespace sn ON sn.oid=sc.relnamespace
 JOIN pg_catalog.pg_class tc ON tc.oid=k.confrelid JOIN pg_catalog.pg_namespace tn ON tn.oid=tc.relnamespace
 CROSS JOIN LATERAL unnest(k.conkey,k.confkey) WITH ORDINALITY AS cols(source_att,target_att,position)
 JOIN pg_catalog.pg_attribute sa ON sa.attrelid=k.conrelid AND sa.attnum=cols.source_att
 JOIN pg_catalog.pg_attribute ta ON ta.attrelid=k.confrelid AND ta.attnum=cols.target_att
 WHERE k.contype='f' AND sn.nspname !~ '^pg_' AND tn.nspname !~ '^pg_'
 ORDER BY k.oid,cols.position`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		lastID := ""
		for rows.Next() {
			var id string
			var f ForeignKey
			var col ForeignKeyColumn
			if err := rows.Scan(&id, &f.Name, &f.Source.Database, &f.Source.Schema, &f.Source.Name, &f.Target.Schema, &f.Target.Name, &col.Source, &col.Target); err != nil {
				return nil, err
			}
			f.Target.Database = f.Source.Database
			if !visible[relationTableKey(f.Source)] || !visible[relationTableKey(f.Target)] {
				continue
			}
			if id != lastID {
				result = append(result, f)
				lastID = id
			}
			result[len(result)-1].Columns = append(result[len(result)-1].Columns, col)
		}
		return result, rows.Err()
	}
	if db.driver == "snowflake" && len(tables) > 0 {
		// Snowflake can declare FKs even when its standard tables do not enforce them.
		type part struct {
			f        ForeignKey
			col      ForeignKeyColumn
			position int
		}
		var parts []part
		scopes := map[string]string{}
		for _, table := range tables {
			key := table.Database + "\x00" + table.Schema
			scopes[key] = quoteIdentifier(table.Database) + "." + quoteIdentifier(table.Schema)
		}
		keys := make([]string, 0, len(scopes))
		for key := range scopes {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			err := func() error {
				rows, err := db.sql.QueryContext(ctx, "SHOW IMPORTED KEYS IN SCHEMA "+scopes[key])
				if err != nil {
					return err
				}
				defer rows.Close()
				columns, err := rows.Columns()
				if err != nil {
					return err
				}
				indices := map[string]int{}
				for i, c := range columns {
					indices[strings.ToLower(c)] = i
				}
				required := []string{"fk_name", "fk_database_name", "fk_schema_name", "fk_table_name", "fk_column_name", "pk_database_name", "pk_schema_name", "pk_table_name", "pk_column_name", "key_sequence"}
				for _, c := range required {
					if _, ok := indices[c]; !ok {
						return fmt.Errorf("Snowflake foreign-key metadata missing %s", c)
					}
				}

				for rows.Next() {
					values := make([]any, len(columns))
					ptrs := make([]any, len(columns))
					for i := range values {
						ptrs[i] = &values[i]
					}
					if err := rows.Scan(ptrs...); err != nil {
						return err
					}
					text := func(key string) string {
						v := values[indices[key]]
						if v == nil {
							return ""
						}
						if b, ok := v.([]byte); ok {
							return string(b)
						}
						return fmt.Sprint(v)
					}
					f := ForeignKey{Name: text("fk_name"), Source: TableName{Database: text("fk_database_name"), Schema: text("fk_schema_name"), Name: text("fk_table_name")}, Target: TableName{Database: text("pk_database_name"), Schema: text("pk_schema_name"), Name: text("pk_table_name")}}
					if !visible[relationTableKey(f.Source)] || !visible[relationTableKey(f.Target)] {
						continue
					}
					n, err := strconv.Atoi(text("key_sequence"))
					if err != nil || n < 1 {
						return fmt.Errorf("invalid foreign-key column position")
					}
					parts = append(parts, part{f, ForeignKeyColumn{Source: text("fk_column_name"), Target: text("pk_column_name")}, n})
				}
				if err := rows.Err(); err != nil {
					return err
				}
				return nil
			}()
			if err != nil {
				return nil, err
			}
		}
		sort.Slice(parts, func(i, j int) bool {
			a, b := relationTableKey(parts[i].f.Source)+"\x00"+parts[i].f.Name, relationTableKey(parts[j].f.Source)+"\x00"+parts[j].f.Name
			if a != b {
				return a < b
			}
			return parts[i].position < parts[j].position
		})
		last := ""
		for _, p := range parts {
			key := relationTableKey(p.f.Source) + "\x00" + p.f.Name
			if key != last {
				result = append(result, p.f)
				last = key
			}
			result[len(result)-1].Columns = append(result[len(result)-1].Columns, p.col)
		}
	}
	return result, nil
}
