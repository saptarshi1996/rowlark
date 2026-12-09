package db

// Editing cells of a table. Every value travels as the text the server gave or
// the user typed, and is cast on the server; nothing goes through a number
// type here.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CellText is a column's value as text.
type CellText struct {
	Column string
	Text   string
	Null   bool
}

// RowEdit changes some cells of one row, found by its primary key as it was
// read.
type RowEdit struct {
	Key []CellText // every column of the key, in the key's order
	Set []CellText
}

// EditQuery is all the changes to one table, made together.
type EditQuery struct {
	Database, Schema, Table string
	Rows                    []RowEdit
}

// ApplyError says which row of an EditQuery the server refused. Nothing was
// changed.
type ApplyError struct {
	Row    int    // index into EditQuery.Rows; -1 when no row is to blame
	Column string // the column the server named, if it did
	Err    error
}

func (e *ApplyError) Error() string { return e.Err.Error() }
func (e *ApplyError) Unwrap() error { return e.Err }

var (
	errGone       = errors.New("the row is no longer there, or its key was changed by someone else")
	errKeyChanged = errors.New("the table's primary key is not what it was when the rows were read; read them again")
)

// check makes sure each row is named by the table's whole key as it is now.
func (q EditQuery) check(key []string) error {
	if len(key) == 0 {
		return &ApplyError{Row: -1, Err: errors.New("the table has no primary key, so no row can be told apart")}
	}
	for i, r := range q.Rows {
		names := make([]string, len(r.Key))
		for j, c := range r.Key {
			names[j] = c.Column
			if c.Null {
				return &ApplyError{Row: i, Column: c.Column, Err: errKeyChanged}
			}
		}
		if !slices.Equal(names, key) || len(r.Set) == 0 {
			return &ApplyError{Row: i, Err: errKeyChanged}
		}
	}
	return nil
}

// ApplyEdits implements Driver. Rows are matched by key and must each match
// exactly one row.
func (p *Postgres) ApplyEdits(ctx context.Context, q EditQuery) error {
	return p.read(ctx, readerKey{database: q.Database}, func(ctx context.Context, conn *pgx.Conn) error {
		key, err := pgPrimaryKey(ctx, conn, q.Schema, q.Table)
		if err != nil {
			return err
		}
		if err := q.check(key); err != nil {
			return err
		}
		types, err := pgColumnTypes(ctx, conn, q.Schema, q.Table)
		if err != nil {
			return err
		}
		pg := conn.PgConn()
		if _, err := pg.Exec(ctx, "BEGIN").ReadAll(); err != nil {
			return err
		}
		fail := func(row int, err error) error {
			_, _ = pg.Exec(ctx, "ROLLBACK").ReadAll()
			var pe *pgconn.PgError
			column := ""
			if errors.As(err, &pe) {
				column = pe.ColumnName
			}
			return &ApplyError{Row: row, Column: column, Err: pgError(err)}
		}
		for i, r := range q.Rows {
			sql, params, err := pgUpdate(q, r, types, false)
			if err != nil {
				return fail(i, err)
			}
			tag, err := pg.ExecParams(ctx, sql, params, nil, nil, nil).Close()
			if err != nil {
				return fail(i, err)
			}
			if tag.RowsAffected() != 1 {
				return fail(i, errGone)
			}
		}
		// A deferred constraint is checked here, so no row is to blame.
		if _, err := pg.Exec(ctx, "COMMIT").ReadAll(); err != nil {
			return fail(-1, err)
		}
		return nil
	})
}

// pgColumnTypes is each column's type as the server writes it, to cast to.
func pgColumnTypes(ctx context.Context, conn *pgx.Conn, schema, table string) (map[string]string, error) {
	rows, err := conn.Query(ctx, `SELECT a.attname::text, format_type(a.atttypid, a.atttypmod)
		FROM pg_attribute a WHERE a.attrelid = `+tableID+` AND a.attnum > 0 AND NOT a.attisdropped`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types := map[string]string{}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, err
		}
		types[name] = typ
	}
	return types, rows.Err()
}

// pgUpdate writes one UPDATE. Values are parameters, each with an explicit
// cast to the column's own type, so the server reads the text exactly. With
// inline the values are written into the statement instead, to be read by
// people; the server is never sent that text.
func pgUpdate(q EditQuery, r RowEdit, types map[string]string, inline bool) (string, [][]byte, error) {
	quote := quoteWith(`"`)
	var params [][]byte
	param := func(c CellText) (string, error) {
		typ, ok := types[c.Column]
		if !ok {
			return "", &ApplyError{Column: c.Column, Err: fmt.Errorf("the table has no column %s", quote(c.Column))}
		}
		if inline {
			if c.Null {
				return "NULL", nil
			}
			return "'" + strings.ReplaceAll(c.Text, "'", "''") + "'::" + typ, nil
		}
		if c.Null {
			params = append(params, nil)
		} else {
			params = append(params, []byte(c.Text))
		}
		return "$" + strconv.Itoa(len(params)) + "::" + typ, nil
	}
	var sets, where []string
	for _, c := range r.Set {
		p, err := param(c)
		if err != nil {
			return "", nil, err
		}
		sets = append(sets, quote(c.Column)+" = "+p)
	}
	for _, c := range r.Key {
		p, err := param(c)
		if err != nil {
			return "", nil, err
		}
		where = append(where, quote(c.Column)+" = "+p)
	}
	return "UPDATE " + pgTable(TableQuery{Schema: q.Schema, Table: q.Table}) + " SET " + strings.Join(sets, ", ") +
		" WHERE " + strings.Join(where, " AND "), params, nil
}

// ApplyEdits implements Driver.
func (m *MySQL) ApplyEdits(ctx context.Context, q EditQuery) error {
	return m.read(ctx, func(ctx context.Context, conn *sql.Conn) error {
		key, err := mysqlPrimaryKey(ctx, conn, q.Database, q.Table)
		if err != nil {
			return err
		}
		if err := q.check(key); err != nil {
			return err
		}
		types, err := mysqlColumnTypes(ctx, conn, q.Database, q.Table)
		if err != nil {
			return err
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		fail := func(row int, err error) error {
			_ = tx.Rollback()
			return &ApplyError{Row: row, Err: mysqlError(err)}
		}
		table := mysqlTable(TableQuery{Database: q.Database, Table: q.Table})
		for i, r := range q.Rows {
			sets, args, where, keyArgs, err := mysqlParts(r, types, false)
			if err != nil {
				return fail(i, err)
			}
			args = append(args, keyArgs...)
			res, err := tx.ExecContext(ctx, "UPDATE "+table+" SET "+sets+" WHERE "+where, args...)
			if err != nil {
				return fail(i, err)
			}
			// MySQL counts the rows that changed, so a value set to what it
			// already was gives 0 as well: look for the row.
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				var one int
				err := tx.QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE "+where, keyArgs...).Scan(&one)
				if errors.Is(err, sql.ErrNoRows) {
					return fail(i, errGone)
				}
				if err != nil {
					return fail(i, err)
				}
			}
		}
		if err := tx.Commit(); err != nil {
			return &ApplyError{Row: -1, Err: mysqlError(err)}
		}
		return nil
	})
}

// mysqlColumnTypes is each column's type as the server writes it ("bigint
// unsigned", "decimal(12,2)").
func mysqlColumnTypes(ctx context.Context, conn *sql.Conn, database, table string) (map[string]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT column_name, column_type FROM information_schema.columns
		WHERE table_schema = COALESCE(NULLIF(?, ''), DATABASE()) AND table_name = ?`, database, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types := map[string]string{}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, err
		}
		types[name] = strings.ToLower(typ)
	}
	return types, rows.Err()
}

// mysqlParts writes the SET and WHERE of one UPDATE, with their values.
// SET has no cast: the server reads the text as the column's type and, in
// strict mode, refuses what does not fit; a cast would turn "abc" into 0 with
// only a warning. WHERE casts the key to its type, because MySQL compares a
// string with a number as two floats, which cannot tell big ids apart.
// With inline the values are written into the text, to be read by people.
func mysqlParts(r RowEdit, types map[string]string, inline bool) (sets string, setArgs []any, where string, whereArgs []any, err error) {
	quote := quoteWith("`")
	value := func(c CellText, placeholder string) string {
		if !inline {
			return placeholder
		}
		if c.Null {
			return "NULL"
		}
		escaped := strings.NewReplacer(`\`, `\\`, "'", "''").Replace(c.Text)
		return strings.Replace(placeholder, "?", "'"+escaped+"'", 1)
	}
	var set, key []string
	for _, c := range r.Set {
		if _, ok := types[c.Column]; !ok {
			return "", nil, "", nil, fmt.Errorf("the table has no column %s", quote(c.Column))
		}
		set = append(set, quote(c.Column)+" = "+value(c, "?"))
		if !inline {
			if c.Null {
				setArgs = append(setArgs, nil)
			} else {
				setArgs = append(setArgs, c.Text)
			}
		}
	}
	for _, c := range r.Key {
		typ, ok := types[c.Column]
		if !ok {
			return "", nil, "", nil, fmt.Errorf("the table has no column %s", quote(c.Column))
		}
		key = append(key, quote(c.Column)+" = "+value(c, mysqlKeyParam(typ)))
		if !inline {
			whereArgs = append(whereArgs, c.Text)
		}
	}
	return strings.Join(set, ", "), setArgs, strings.Join(key, " AND "), whereArgs, nil
}

func mysqlKeyParam(columnType string) string {
	base := columnType
	if i := strings.IndexAny(columnType, "( "); i >= 0 {
		base = columnType[:i]
	}
	switch base {
	case "tinyint", "smallint", "mediumint", "int", "integer", "bigint":
		if strings.Contains(columnType, "unsigned") {
			return "CAST(? AS UNSIGNED)"
		}
		return "CAST(? AS SIGNED)"
	case "decimal", "numeric":
		if i, j := strings.Index(columnType, "("), strings.Index(columnType, ")"); i > 0 && j > i {
			return "CAST(? AS DECIMAL" + columnType[i:j+1] + ")"
		}
		return "CAST(? AS DECIMAL)"
	}
	return "?"
}

// ReadSQL implements Driver.
func (p *Postgres) ReadSQL(ctx context.Context, q TableQuery) (string, error) {
	var out string
	err := p.read(ctx, readerKey{database: q.Database}, func(ctx context.Context, conn *pgx.Conn) error {
		key, err := pgPrimaryKey(ctx, conn, q.Schema, q.Table)
		out = q.statement("*", pgTable(q), quoteWith(`"`), key) + ";"
		return err
	})
	return out, err
}

// EditSQL implements Driver.
func (p *Postgres) EditSQL(ctx context.Context, q EditQuery) ([]string, error) {
	var out []string
	err := p.read(ctx, readerKey{database: q.Database}, func(ctx context.Context, conn *pgx.Conn) error {
		key, err := pgPrimaryKey(ctx, conn, q.Schema, q.Table)
		if err != nil {
			return err
		}
		if err := q.check(key); err != nil {
			return err
		}
		types, err := pgColumnTypes(ctx, conn, q.Schema, q.Table)
		if err != nil {
			return err
		}
		out = []string{"BEGIN;"}
		for _, r := range q.Rows {
			sql, _, err := pgUpdate(q, r, types, true)
			if err != nil {
				return err
			}
			out = append(out, sql+";")
		}
		out = append(out, "COMMIT;")
		return nil
	})
	return out, err
}

// ReadSQL implements Driver.
func (m *MySQL) ReadSQL(ctx context.Context, q TableQuery) (string, error) {
	var out string
	err := m.read(ctx, func(ctx context.Context, conn *sql.Conn) error {
		key, err := mysqlPrimaryKey(ctx, conn, q.Database, q.Table)
		out = q.statement("*", mysqlTable(q), quoteWith("`"), key) + ";"
		return err
	})
	return out, err
}

// EditSQL implements Driver.
func (m *MySQL) EditSQL(ctx context.Context, q EditQuery) ([]string, error) {
	var out []string
	err := m.read(ctx, func(ctx context.Context, conn *sql.Conn) error {
		key, err := mysqlPrimaryKey(ctx, conn, q.Database, q.Table)
		if err != nil {
			return err
		}
		if err := q.check(key); err != nil {
			return err
		}
		types, err := mysqlColumnTypes(ctx, conn, q.Database, q.Table)
		if err != nil {
			return err
		}
		table := mysqlTable(TableQuery{Database: q.Database, Table: q.Table})
		out = []string{"START TRANSACTION;"}
		for _, r := range q.Rows {
			sets, _, where, _, err := mysqlParts(r, types, true)
			if err != nil {
				return err
			}
			out = append(out, "UPDATE "+table+" SET "+sets+" WHERE "+where+";")
		}
		out = append(out, "COMMIT;")
		return nil
	})
	return out, err
}
