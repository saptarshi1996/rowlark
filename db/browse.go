package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ObjectKind is what sort of thing a database holds.
type ObjectKind int

const (
	TableObject ObjectKind = iota
	ViewObject
	MaterializedViewObject
	FunctionObject
	ProcedureObject
	SequenceObject
	TypeObject
)

// Object is one thing in a schema.
type Object struct {
	Name string
	Kind ObjectKind
	Rows int64 // the server's estimate, or -1 when it has none
}

// Schema is a namespace and what is in it. MySQL has no schemas inside a
// database, so it answers with one that has no name.
type Schema struct {
	Name    string
	Objects []Object
}

// Browse lists what a database holds; "" is the one connected to. Postgres can
// only look into another database over a connection to it.
func (p *Postgres) Browse(ctx context.Context, database string) ([]Schema, error) {
	p.metaMu.Lock()
	defer p.metaMu.Unlock()
	conn, err := p.metaConn(ctx)
	if err != nil {
		return nil, err
	}
	if database != "" {
		var current string
		if err := conn.QueryRow(ctx, "SELECT current_database()::text").Scan(&current); err != nil {
			return nil, pgError(err)
		}
		if database != current {
			config := p.config.Copy()
			config.Database = database
			if conn, err = pgx.ConnectConfig(ctx, config); err != nil {
				return nil, pgError(err)
			}
			defer conn.Close(context.Background())
		}
	}

	// DISTINCT folds overloaded functions into one line. Functions that came
	// with an extension are left out: they would bury the user's own.
	rows, err := conn.Query(ctx, `SELECT * FROM (
		SELECT DISTINCT n.nspname::text AS schema, COALESCE(o.name, '') AS name,
		       COALESCE(o.kind, -1) AS kind, COALESCE(o.rows, -1) AS estimate
		FROM pg_namespace n LEFT JOIN (
			SELECT relnamespace AS ns, relname::text AS name,
			       CASE relkind WHEN 'v' THEN 1 WHEN 'm' THEN 2 WHEN 'S' THEN 5 ELSE 0 END AS kind,
			       CASE WHEN relkind IN ('r', 'm') THEN GREATEST(reltuples::bigint, -1) ELSE -1 END AS rows
			FROM pg_class WHERE relkind IN ('r', 'p', 'v', 'm', 'f', 'S')
			UNION ALL
			SELECT pronamespace, proname::text, CASE prokind WHEN 'p' THEN 4 ELSE 3 END, -1 FROM pg_proc f
			WHERE NOT EXISTS (SELECT 1 FROM pg_depend d
			                  WHERE d.classid = 'pg_proc'::regclass AND d.objid = f.oid AND d.deptype = 'e')
			UNION ALL
			SELECT typnamespace, typname::text, 6, -1 FROM pg_type t
			WHERE typtype IN ('e', 'd', 'r')
			   OR (typtype = 'c' AND (SELECT relkind FROM pg_class WHERE oid = t.typrelid) = 'c')
		) o ON o.ns = n.oid
		WHERE n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
	) AS found ORDER BY schema <> 'public', schema, kind, name`)
	if err != nil {
		return nil, pgError(err)
	}
	var out []Schema
	var schema string
	var o Object
	var kind int
	_, err = pgx.ForEachRow(rows, []any{&schema, &o.Name, &kind, &o.Rows}, func() error {
		if len(out) == 0 || out[len(out)-1].Name != schema {
			out = append(out, Schema{Name: schema})
		}
		if kind >= 0 { // -1 is a schema with nothing in it
			o.Kind = ObjectKind(kind)
			out[len(out)-1].Objects = append(out[len(out)-1].Objects, o)
		}
		return nil
	})
	return out, pgError(err)
}

// Databases lists the databases this user can see, without the server's own.
// Browsing uses the pool, so it never waits for the user's query.
func (m *MySQL) Databases(ctx context.Context) ([]string, error) {
	rows, err := m.pool.QueryContext(ctx, `SELECT schema_name FROM information_schema.schemata
		WHERE schema_name NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys') ORDER BY schema_name`)
	if err != nil {
		return nil, mysqlError(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, mysqlError(err)
		}
		out = append(out, name)
	}
	return out, mysqlError(rows.Err())
}

// Browse lists what a database holds; "" is the one connected to.
func (m *MySQL) Browse(ctx context.Context, database string) ([]Schema, error) {
	rows, err := m.pool.QueryContext(ctx, `
		SELECT table_name AS name,
		       CASE table_type WHEN 'VIEW' THEN 1 WHEN 'SEQUENCE' THEN 5 ELSE 0 END AS kind,
		       CASE table_type WHEN 'BASE TABLE' THEN COALESCE(table_rows, -1) ELSE -1 END AS estimate
		FROM information_schema.tables WHERE table_schema = COALESCE(NULLIF(?, ''), DATABASE())
		UNION ALL
		SELECT routine_name, CASE routine_type WHEN 'PROCEDURE' THEN 4 ELSE 3 END, -1
		FROM information_schema.routines WHERE routine_schema = COALESCE(NULLIF(?, ''), DATABASE())
		ORDER BY kind, name`, database, database)
	if err != nil {
		return nil, mysqlError(err)
	}
	defer rows.Close()
	schema := Schema{}
	for rows.Next() {
		var o Object
		var kind int
		if err := rows.Scan(&o.Name, &kind, &o.Rows); err != nil {
			return nil, mysqlError(err)
		}
		o.Kind = ObjectKind(kind)
		schema.Objects = append(schema.Objects, o)
	}
	return []Schema{schema}, mysqlError(rows.Err())
}
