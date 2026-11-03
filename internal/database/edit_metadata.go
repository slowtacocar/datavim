package database

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type PrimaryKey struct {
	Table   TableName `json:"table"`
	Columns []string  `json:"columns"`
}
type ColumnMeta struct {
	Table      TableName `json:"table"`
	Name       string    `json:"name"`
	DataType   string    `json:"data_type"`
	Nullable   bool      `json:"nullable"`
	HasDefault bool      `json:"has_default"`
	Generated  bool      `json:"generated"`
}
type sqlMetadataQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func tableEditMetadata(ctx context.Context, db *Database, tables []TableName, q sqlMetadataQuerier) ([]PrimaryKey, []ColumnMeta, error) {
	visible := map[string]bool{}
	for _, table := range tables {
		visible[RelationTableKey(table)] = true
	}
	keys := map[string]map[int]string{}
	descriptors := map[string]TableName{}
	var columns []ColumnMeta
	add := func(c ColumnMeta, position int) {
		key := RelationTableKey(c.Table)
		found := visible[key]
		if !found && db.pg != nil {
			for _, table := range tables {
				if SameTable(c.Table, table, db.driver) {
					found = true
					break
				}
			}
		}
		if !found {
			return
		}
		columns = append(columns, c)
		descriptors[key] = c.Table
		if position > 0 {
			if keys[key] == nil {
				keys[key] = map[int]string{}
			}
			keys[key][position] = c.Name
		}
	}
	if db.pg != nil {
		query := `SELECT pg_catalog.current_database(),n.nspname,c.relname,a.attname,
 pg_catalog.format_type(a.atttypid,a.atttypmod),NOT a.attnotnull,
 (d.oid IS NOT NULL OR a.attidentity<>''),(a.attgenerated<>'' OR a.attidentity='a'),COALESCE(pg_catalog.array_position(k.conkey,a.attnum),0)
 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid=a.attrelid
 JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid=c.oid AND d.adnum=a.attnum
 LEFT JOIN pg_catalog.pg_constraint k ON k.conrelid=c.oid AND k.contype='p'
 WHERE c.relkind IN ('r','p') AND a.attnum>0 AND NOT a.attisdropped AND n.nspname !~ '^pg_'
`
		var args []any
		if len(tables) == 1 {
			query += ` AND n.nspname=$1 AND c.relname=$2`
			args = []any{tables[0].Schema, tables[0].Name}
		}
		query += ` ORDER BY n.nspname,c.relname,a.attnum`
		rows, err := db.pg.Query(ctx, query, args...)
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var c ColumnMeta
			var position int
			if err := rows.Scan(&c.Table.Database, &c.Table.Schema, &c.Table.Name, &c.Name, &c.DataType, &c.Nullable, &c.HasDefault, &c.Generated, &position); err != nil {
				return nil, nil, err
			}
			add(c, position)
		}
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	} else if db.driver == "demo" {
		if q == nil {
			q = db.sql
		}
		for _, table := range tables {
			rows, err := q.QueryContext(ctx, `SELECT name,type,"notnull",dflt_value,pk FROM pragma_table_info(?) ORDER BY cid`, table.Name)
			if err != nil {
				return nil, nil, err
			}
			for rows.Next() {
				c := ColumnMeta{Table: table}
				var notNull, position int
				var def sql.NullString
				if err := rows.Scan(&c.Name, &c.DataType, &notNull, &def, &position); err != nil {
					rows.Close()
					return nil, nil, err
				}
				c.Nullable = notNull == 0 && position == 0
				c.HasDefault = def.Valid || position > 0 && strings.EqualFold(c.DataType, "INTEGER")
				add(c, position)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, nil, err
			}
		}
	} else if db.driver == "snowflake" {
		if q == nil {
			q = db.sql
		}
		scopes := map[string]TableName{}
		for _, table := range tables {
			scopes[table.Database+"\x00"+table.Schema] = table
		}
		for _, scope := range scopes {
			rows, err := q.QueryContext(ctx, "SHOW PRIMARY KEYS IN SCHEMA "+QuoteIdentifier(scope.Database)+"."+QuoteIdentifier(scope.Schema))
			if err != nil {
				return nil, nil, err
			}
			names, err := rows.Columns()
			if err != nil {
				rows.Close()
				return nil, nil, err
			}
			indices := map[string]int{}
			for i, name := range names {
				indices[strings.ToLower(name)] = i
			}
			for _, name := range []string{"database_name", "schema_name", "table_name", "column_name", "key_sequence"} {
				if _, ok := indices[name]; !ok {
					rows.Close()
					return nil, nil, fmt.Errorf("primary-key metadata missing %s", name)
				}
			}
			for rows.Next() {
				values := make([]any, len(names))
				ptrs := make([]any, len(names))
				for i := range values {
					ptrs[i] = &values[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					return nil, nil, err
				}
				text := func(key string) string {
					v := values[indices[key]]
					if b, ok := v.([]byte); ok {
						return string(b)
					}
					return fmt.Sprint(v)
				}
				table := TableName{Database: text("database_name"), Schema: text("schema_name"), Name: text("table_name")}
				key := RelationTableKey(table)
				if !visible[key] {
					continue
				}
				position, err := strconv.Atoi(text("key_sequence"))
				if err != nil || position < 1 {
					rows.Close()
					return nil, nil, fmt.Errorf("invalid primary-key position")
				}
				if keys[key] == nil {
					keys[key] = map[int]string{}
				}
				keys[key][position] = text("column_name")
				descriptors[key] = table
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, nil, err
			}
		}
		if len(keys) > 0 {
			for _, scope := range scopes {
				query := `SELECT TABLE_CATALOG,TABLE_SCHEMA,TABLE_NAME,COLUMN_NAME,DATA_TYPE,IS_NULLABLE,COLUMN_DEFAULT,IS_IDENTITY FROM ` + QuoteIdentifier(scope.Database) + `."INFORMATION_SCHEMA"."COLUMNS" WHERE TABLE_SCHEMA=? ORDER BY TABLE_NAME,ORDINAL_POSITION`
				rows, err := q.QueryContext(ctx, query, scope.Schema)
				if err != nil {
					return nil, nil, err
				}
				for rows.Next() {
					var c ColumnMeta
					var nullable, identity string
					var def sql.NullString
					if err := rows.Scan(&c.Table.Database, &c.Table.Schema, &c.Table.Name, &c.Name, &c.DataType, &nullable, &def, &identity); err != nil {
						rows.Close()
						return nil, nil, err
					}
					c.Nullable = nullable == "YES"
					c.HasDefault = def.Valid || identity == "YES"
					c.Generated = identity == "YES"
					if visible[RelationTableKey(c.Table)] {
						columns = append(columns, c)
					}
				}
				err = rows.Err()
				rows.Close()
				if err != nil {
					return nil, nil, err
				}
			}
		}
	}
	var result []PrimaryKey
	for key, parts := range keys {
		pk := PrimaryKey{Table: descriptors[key]}
		for i := 1; i <= len(parts); i++ {
			name, ok := parts[i]
			if !ok {
				return nil, nil, fmt.Errorf("incomplete primary key")
			}
			pk.Columns = append(pk.Columns, name)
		}
		result = append(result, pk)
	}
	sort.Slice(result, func(i, j int) bool { return RelationTableKey(result[i].Table) < RelationTableKey(result[j].Table) })
	return result, columns, nil
}
func (s CatalogSnapshot) TableMetadata(table TableName, driver string) (PrimaryKey, []ColumnMeta) {
	var pk PrimaryKey
	for _, key := range s.PrimaryKeys {
		if SameTable(key.Table, table, driver) {
			pk = key
			break
		}
	}
	var columns []ColumnMeta
	for _, c := range s.Columns {
		if SameTable(c.Table, table, driver) {
			columns = append(columns, c)
		}
	}
	return pk, columns
}
