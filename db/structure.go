package db

// What the Structure and Source screens show, read from the server's own
// catalogs. Everything is text exactly as the server writes it.

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ObjectRef names one thing in a database. MySQL has no Schema.
type ObjectRef struct {
	Database, Schema, Name string
	Kind                   ObjectKind
}

// Section is a small table of text: one section of the Structure screen.
type Section struct {
	Head []string
	Rows [][]string
}

// Definition is what an object is made of: SQL that makes it, or when it has
// none (a type, in Postgres), a list of properties.
type Definition struct {
	SQL        string
	Properties Section
}

// textRows reads every row of a pgx query whose columns are all text.
func pgSection(ctx context.Context, conn *pgx.Conn, head []string, query string, args ...any) (Section, error) {
	out := Section{Head: head, Rows: [][]string{}}
	rows, err := conn.Query(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		row := make([]string, len(head))
		dest := make([]any, len(head))
		for i := range row {
			dest[i] = &row[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, row)
	}
	return out, rows.Err()
}

// colnames lists the columns of a key, by number, in order.
func colnames(numbers, table string) string {
	return `(SELECT string_agg(a.attname::text, ', ' ORDER BY k.ord) FROM unnest(` + numbers + `) WITH ORDINALITY AS k(attnum, ord)
		JOIN pg_attribute a ON a.attrelid = ` + table + ` AND a.attnum = k.attnum)`
}

// pgSections are the sections, by name. $1 is the schema and $2 the object.
var pgSections = map[string]struct {
	head  []string
	query string
}{
	"Columns": {[]string{"Column", "Type", "Nullable", "Default", "Key"}, `
		SELECT a.attname::text, format_type(a.atttypid, a.atttypmod),
		       CASE WHEN a.attnotnull THEN 'no' ELSE 'yes' END,
		       COALESCE(pg_get_expr(d.adbin, d.adrelid), ''),
		       CASE WHEN EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conrelid = a.attrelid AND c.contype = 'p' AND a.attnum = ANY (c.conkey)) THEN 'primary'
		            WHEN EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conrelid = a.attrelid AND c.contype = 'u' AND a.attnum = ANY (c.conkey)) THEN 'unique'
		            ELSE '' END
		FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		WHERE a.attrelid = ` + tableID + ` AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`},
	"Indexes": {[]string{"Name", "Columns", "Method", "Unique"}, `
		SELECT c.relname::text,
		       COALESCE((SELECT string_agg(pg_get_indexdef(i.indexrelid, k, true), ', ' ORDER BY k) FROM generate_series(1, i.indnkeyatts::int) AS k), ''),
		       am.amname::text, CASE WHEN i.indisunique THEN 'yes' ELSE 'no' END
		FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_am am ON am.oid = c.relam
		WHERE i.indrelid = ` + tableID + ` ORDER BY NOT i.indisprimary, c.relname`},
	// Foreign keys have a section of their own, and NOT NULL is in Columns.
	"Constraints": {[]string{"Name", "Type", "Definition"}, `
		SELECT conname::text, CASE contype WHEN 'p' THEN 'primary key' WHEN 'u' THEN 'unique' WHEN 'c' THEN 'check'
		                                   WHEN 'x' THEN 'exclude' ELSE contype::text END,
		       pg_get_constraintdef(oid, true)
		FROM pg_constraint WHERE conrelid = ` + tableID + ` AND contype NOT IN ('f', 't', 'n')
		ORDER BY contype <> 'p', contype, conname`},
	"Foreign keys": {[]string{"Name", "Columns", "References", "On delete"}, `
		SELECT conname::text, ` + colnames("conkey", "conrelid") + `,
		       confrelid::regclass::text || ' (' || ` + colnames("confkey", "confrelid") + ` || ')',
		       CASE confdeltype WHEN 'a' THEN 'NO ACTION' WHEN 'r' THEN 'RESTRICT' WHEN 'c' THEN 'CASCADE'
		                        WHEN 'n' THEN 'SET NULL' ELSE 'SET DEFAULT' END
		FROM pg_constraint WHERE conrelid = ` + tableID + ` AND contype = 'f' ORDER BY conname`},
	"Triggers": {[]string{"Name", "When", "Event", "Function"}, `
		SELECT t.tgname::text,
		       CASE WHEN t.tgtype & 2 <> 0 THEN 'before' WHEN t.tgtype & 64 <> 0 THEN 'instead of' ELSE 'after' END,
		       concat_ws(', ', CASE WHEN t.tgtype & 4 <> 0 THEN 'insert' END, CASE WHEN t.tgtype & 8 <> 0 THEN 'delete' END,
		                       CASE WHEN t.tgtype & 16 <> 0 THEN 'update' END, CASE WHEN t.tgtype & 32 <> 0 THEN 'truncate' END),
		       p.proname::text || '()'
		FROM pg_trigger t JOIN pg_proc p ON p.oid = t.tgfoid
		WHERE t.tgrelid = ` + tableID + ` AND NOT t.tgisinternal ORDER BY t.tgname`},
}

// Structure reads one section of the Structure screen.
func (p *Postgres) Structure(ctx context.Context, o ObjectRef, part string) (Section, error) {
	section, ok := pgSections[part]
	if !ok {
		return Section{}, fmt.Errorf("there is no section called %q", part)
	}
	var out Section
	err := p.read(ctx, readerKey{database: o.Database}, func(ctx context.Context, conn *pgx.Conn) (err error) {
		out, err = pgSection(ctx, conn, section.head, section.query, o.Schema, o.Name)
		return err
	})
	return out, err
}

// Definition reads what a view, function, procedure, sequence or type is.
func (p *Postgres) Definition(ctx context.Context, o ObjectRef) (Definition, error) {
	var out Definition
	err := p.read(ctx, readerKey{database: o.Database}, func(ctx context.Context, conn *pgx.Conn) error {
		quote := quoteWith(`"`)
		full := quote(o.Schema) + "." + quote(o.Name)
		switch o.Kind {
		case ViewObject, MaterializedViewObject:
			var body string
			if err := conn.QueryRow(ctx, `SELECT pg_get_viewdef(`+tableID+`, true)`, o.Schema, o.Name).Scan(&body); err != nil {
				return err
			}
			create := "CREATE VIEW "
			if o.Kind == MaterializedViewObject {
				create = "CREATE MATERIALIZED VIEW "
			}
			out.SQL = create + full + " AS\n" + strings.TrimSpace(body)
		case FunctionObject, ProcedureObject:
			// Overloads each have a definition. Aggregates have none to show.
			rows, err := conn.Query(ctx, `SELECT pg_get_functiondef(f.oid) FROM pg_proc f JOIN pg_namespace n ON n.oid = f.pronamespace
				WHERE n.nspname = $1 AND f.proname = $2 AND f.prokind IN ('f', 'p') ORDER BY f.oid`, o.Schema, o.Name)
			if err != nil {
				return err
			}
			defer rows.Close()
			var all []string
			for rows.Next() {
				var def string
				if err := rows.Scan(&def); err != nil {
					return err
				}
				all = append(all, strings.TrimSpace(def))
			}
			out.SQL = strings.Join(all, "\n\n")
			return rows.Err()
		case SequenceObject:
			var v [7]string
			err := conn.QueryRow(ctx, `SELECT data_type::text, start_value::text, increment_by::text, min_value::text, max_value::text,
				CASE WHEN cycle THEN 'yes' ELSE 'no' END, COALESCE(last_value::text, '')
				FROM pg_sequences WHERE schemaname = $1 AND sequencename = $2`, o.Schema, o.Name).
				Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6])
			if err != nil {
				return err
			}
			out.Properties = Section{Head: []string{"Property", "Value"}, Rows: [][]string{
				{"Type", v[0]}, {"Start", v[1]}, {"Increment", v[2]}, {"Minimum", v[3]}, {"Maximum", v[4]}, {"Cycles", v[5]}, {"Last value", v[6]},
			}}
		case TypeObject:
			var kind, base string
			err := conn.QueryRow(ctx, `SELECT t.typtype::text, CASE WHEN t.typtype = 'd' THEN format_type(t.typbasetype, t.typtypmod) ELSE '' END
				FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname = $1 AND t.typname = $2`, o.Schema, o.Name).Scan(&kind, &base)
			if err != nil {
				return err
			}
			if kind == "e" {
				out.Properties, err = pgSection(ctx, conn, []string{"Value"}, `SELECT e.enumlabel::text FROM pg_enum e
					JOIN pg_type t ON t.oid = e.enumtypid JOIN pg_namespace n ON n.oid = t.typnamespace
					WHERE n.nspname = $1 AND t.typname = $2 ORDER BY e.enumsortorder`, o.Schema, o.Name)
				return err
			}
			names := map[string]string{"d": "domain", "r": "range", "c": "composite"}
			out.Properties = Section{Head: []string{"Property", "Value"}, Rows: [][]string{{"Kind", names[kind]}}}
			if base != "" {
				out.Properties.Rows = append(out.Properties.Rows, []string{"Base type", base})
			}
		}
		return nil
	})
	return out, err
}

// mysqlSection reads every row of a query whose columns are all text.
func mysqlSection(ctx context.Context, conn *sql.Conn, head []string, query string, args ...any) (Section, error) {
	out := Section{Head: head, Rows: [][]string{}}
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		row := make([]sql.NullString, len(head))
		dest := make([]any, len(head))
		for i := range row {
			dest[i] = &row[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return out, err
		}
		text := make([]string, len(head))
		for i, v := range row {
			text[i] = v.String
		}
		out.Rows = append(out.Rows, text)
	}
	return out, rows.Err()
}

// inDatabase is the schema to look in: the named one, or the connected one.
const inDatabase = `COALESCE(NULLIF(?, ''), DATABASE())`

// mysqlSections are the sections. The first ? is the database and the second the
// table. MariaDB and MySQL agree on all of these.
var mysqlSections = map[string]struct {
	head  []string
	query string
}{
	"Columns": {[]string{"Column", "Type", "Nullable", "Default", "Key"}, `
		SELECT column_name, column_type, IF(is_nullable = 'YES', 'yes', 'no'),
		       CASE WHEN extra LIKE '%auto_increment%' THEN 'auto_increment' ELSE COALESCE(column_default, '') END,
		       CASE column_key WHEN 'PRI' THEN 'primary' WHEN 'UNI' THEN 'unique' ELSE '' END
		FROM information_schema.columns WHERE table_schema = ` + inDatabase + ` AND table_name = ? ORDER BY ordinal_position`},
	"Indexes": {[]string{"Name", "Columns", "Method", "Unique"}, `
		SELECT index_name, GROUP_CONCAT(COALESCE(column_name, '(expression)') ORDER BY seq_in_index SEPARATOR ', '),
		       index_type, IF(MIN(non_unique) = 0, 'yes', 'no')
		FROM information_schema.statistics WHERE table_schema = ` + inDatabase + ` AND table_name = ?
		GROUP BY index_name, index_type ORDER BY index_name <> 'PRIMARY', index_name`},
	"Constraints": {[]string{"Name", "Type", "Definition"}, `
		SELECT tc.constraint_name, LOWER(tc.constraint_type),
		       CASE WHEN tc.constraint_type = 'CHECK' THEN CONCAT('CHECK (', cc.check_clause, ')')
		            ELSE CONCAT(tc.constraint_type, ' (', (SELECT GROUP_CONCAT(k.column_name ORDER BY k.ordinal_position SEPARATOR ', ')
		                 FROM information_schema.key_column_usage k
		                 WHERE k.constraint_schema = tc.constraint_schema AND k.table_name = tc.table_name
		                   AND k.constraint_name = tc.constraint_name), ')') END
		FROM information_schema.table_constraints tc
		LEFT JOIN information_schema.check_constraints cc ON cc.constraint_schema = tc.constraint_schema AND cc.constraint_name = tc.constraint_name
		WHERE tc.table_schema = ` + inDatabase + ` AND tc.table_name = ? AND tc.constraint_type <> 'FOREIGN KEY'
		ORDER BY tc.constraint_type <> 'PRIMARY KEY', tc.constraint_type, tc.constraint_name`},
	"Foreign keys": {[]string{"Name", "Columns", "References", "On delete"}, `
		SELECT k.constraint_name, GROUP_CONCAT(k.column_name ORDER BY k.ordinal_position SEPARATOR ', '),
		       CONCAT(IF(k.referenced_table_schema = k.table_schema, '', CONCAT(k.referenced_table_schema, '.')), k.referenced_table_name,
		              ' (', GROUP_CONCAT(k.referenced_column_name ORDER BY k.ordinal_position SEPARATOR ', '), ')'),
		       r.delete_rule
		FROM information_schema.key_column_usage k
		JOIN information_schema.referential_constraints r
		  ON r.constraint_schema = k.constraint_schema AND r.constraint_name = k.constraint_name AND r.table_name = k.table_name
		WHERE k.table_schema = ` + inDatabase + ` AND k.table_name = ? AND k.referenced_table_name IS NOT NULL
		GROUP BY k.constraint_name, k.table_schema, k.referenced_table_schema, k.referenced_table_name, r.delete_rule
		ORDER BY k.constraint_name`},
	"Triggers": {[]string{"Name", "When", "Event", "Statement"}, `
		SELECT trigger_name, LOWER(action_timing), LOWER(event_manipulation), action_statement
		FROM information_schema.triggers WHERE trigger_schema = ` + inDatabase + ` AND event_object_table = ? ORDER BY trigger_name`},
}

// Structure reads one section of the Structure screen.
func (m *MySQL) Structure(ctx context.Context, o ObjectRef, part string) (Section, error) {
	section, ok := mysqlSections[part]
	if !ok {
		return Section{}, fmt.Errorf("there is no section called %q", part)
	}
	var out Section
	err := m.read(ctx, func(ctx context.Context, conn *sql.Conn) (err error) {
		out, err = mysqlSection(ctx, conn, section.head, section.query, o.Database, o.Name)
		return err
	})
	return out, err
}

// Definition reads what a view, function, procedure or sequence is, as the
// server writes it out.
func (m *MySQL) Definition(ctx context.Context, o ObjectRef) (Definition, error) {
	var out Definition
	quote := quoteWith("`")
	full := quote(o.Name)
	if o.Database != "" {
		full = quote(o.Database) + "." + full
	}
	// SHOW CREATE answers with the statement in a different column for each.
	what, at := "", 0
	switch o.Kind {
	case ViewObject:
		what, at = "VIEW", 1
	case FunctionObject:
		what, at = "FUNCTION", 2
	case ProcedureObject:
		what, at = "PROCEDURE", 2
	case SequenceObject:
		what, at = "SEQUENCE", 1
	default:
		return out, nil
	}
	err := m.read(ctx, func(ctx context.Context, conn *sql.Conn) error {
		rows, err := conn.QueryContext(ctx, "SHOW CREATE "+what+" "+full)
		if err != nil {
			return err
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			return err
		}
		if rows.Next() {
			values := make([]sql.NullString, len(columns))
			dest := make([]any, len(columns))
			for i := range values {
				dest[i] = &values[i]
			}
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			out.SQL = values[at].String
		}
		return rows.Err()
	})
	return out, err
}
