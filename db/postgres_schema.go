package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type TableInfo struct {
	Name, Kind    string
	EstimatedRows int64 // -1 when the server has no estimate yet
}

type ColumnInfo struct {
	Name, Type          string
	Nullable            bool
	Default             string
	Identity, Generated bool
}

type IndexInfo struct {
	Name               string
	Columns            []string
	Unique, Primary    bool
	Method, Definition string
}

type ForeignKey struct {
	Name                string
	Columns             []string
	RefSchema, RefTable string
	RefColumns          []string
	OnUpdate, OnDelete  string
}

type TableDetails struct {
	Columns     []ColumnInfo
	PrimaryKey  []string
	Indexes     []IndexInfo
	ForeignKeys []ForeignKey
}

// Databases lists the databases this user can connect to.
func (p *Postgres) Databases(ctx context.Context) ([]string, error) {
	return query(ctx, p, pgx.RowTo[string],
		`SELECT datname::text FROM pg_database
		 WHERE NOT datistemplate AND datallowconn AND has_database_privilege(datname, 'CONNECT')
		 ORDER BY datname`)
}

// Schemas lists schemas, without Postgres's internal ones.
func (p *Postgres) Schemas(ctx context.Context) ([]string, error) {
	return query(ctx, p, pgx.RowTo[string],
		`SELECT nspname::text FROM pg_namespace
		 WHERE nspname <> 'information_schema' AND nspname NOT LIKE 'pg\_%' ORDER BY nspname`)
}

// Tables lists tables and views in a schema.
func (p *Postgres) Tables(ctx context.Context, schema string) ([]TableInfo, error) {
	return query(ctx, p, pgx.RowToStructByPos[TableInfo],
		`SELECT c.relname::text,
		        CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized view'
		                       WHEN 'f' THEN 'foreign table' ELSE 'table' END,
		        GREATEST(c.reltuples::bigint, -1)
		 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'f') ORDER BY c.relname`, schema)
}

// %I quotes names that need it; an unknown table gives the server's own error.
const tableID = `format('%I.%I', $1::text, $2::text)::regclass`

// names turns a list of column numbers into names, in order.
func names(numbers, table, extra string) string {
	return `COALESCE((SELECT array_agg(a.attname::text ORDER BY k.ord)
		FROM unnest(` + numbers + `) WITH ORDINALITY AS k(attnum, ord)
		JOIN pg_attribute a ON a.attrelid = ` + table + ` AND a.attnum = k.attnum ` + extra + `), ARRAY[]::text[])`
}

func fkAction(column string) string {
	return `CASE ` + column + ` WHEN 'a' THEN 'NO ACTION' WHEN 'r' THEN 'RESTRICT' WHEN 'c' THEN 'CASCADE'
		WHEN 'n' THEN 'SET NULL' WHEN 'd' THEN 'SET DEFAULT' ELSE ` + column + `::text END`
}

// Describe returns columns, primary key, indexes and foreign keys.
func (p *Postgres) Describe(ctx context.Context, schema, table string) (d TableDetails, err error) {
	d.Columns, err = query(ctx, p, pgx.RowToStructByPos[ColumnInfo],
		`SELECT a.attname::text, format_type(a.atttypid, a.atttypmod), NOT a.attnotnull,
		        COALESCE(pg_get_expr(d.adbin, d.adrelid), ''), a.attidentity <> '', a.attgenerated <> ''
		 FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		 WHERE a.attrelid = `+tableID+` AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`, schema, table)
	if err != nil {
		return d, err
	}
	// Entries past indnkeyatts are INCLUDE columns, not part of the key.
	d.Indexes, err = query(ctx, p, pgx.RowToStructByPos[IndexInfo],
		`SELECT i.relname::text, `+names("ix.indkey::int2[]", "ix.indrelid", "WHERE k.attnum > 0 AND k.ord <= ix.indnkeyatts")+`,
		        ix.indisunique, ix.indisprimary, am.amname::text, pg_get_indexdef(ix.indexrelid)
		 FROM pg_index ix JOIN pg_class i ON i.oid = ix.indexrelid JOIN pg_am am ON am.oid = i.relam
		 WHERE ix.indrelid = `+tableID+` ORDER BY ix.indisprimary DESC, i.relname`, schema, table)
	if err != nil {
		return d, err
	}
	for _, i := range d.Indexes {
		if i.Primary {
			d.PrimaryKey = i.Columns
		}
	}
	d.ForeignKeys, err = query(ctx, p, pgx.RowToStructByPos[ForeignKey],
		`SELECT con.conname::text, `+names("con.conkey", "con.conrelid", "")+`, rn.nspname::text, rc.relname::text,
		        `+names("con.confkey", "con.confrelid", "")+`, `+fkAction("con.confupdtype")+`, `+fkAction("con.confdeltype")+`
		 FROM pg_constraint con JOIN pg_class rc ON rc.oid = con.confrelid
		 JOIN pg_namespace rn ON rn.oid = rc.relnamespace
		 WHERE con.contype = 'f' AND con.conrelid = `+tableID+` ORDER BY con.conname`, schema, table)
	return d, err
}
