package db

// Reading a table's rows. Rowlark writes this SQL itself, so unlike the user's
// own statements it may be limited and ordered. It runs on connections of its
// own, which take one statement at a time: whatever is typed in the filter box
// can only filter.

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TableQuery asks for a block of the rows of a table or view.
type TableQuery struct {
	Database, Schema, Table string
	Where                   string // the user's filter as typed, "" for none
	Offset, Limit           int
}

// Block is some rows of a table.
type Block struct {
	Columns []Column
	Rows    [][]Value
	Key     []string // the primary key's columns; none when the table has no key
}

// statement writes the SELECT. The filter is on lines of its own, so that a
// comment at its end cannot swallow what follows.
func (q TableQuery) statement(what, table string, quote func(string) string, key []string) string {
	s := "SELECT " + what + " FROM " + table
	if strings.TrimSpace(q.Where) != "" {
		s += " WHERE (\n" + q.Where + "\n)"
	}
	if what != "*" {
		return s
	}
	// There is no sort of our own: the user sorts with ORDER BY in the SQL tab.
	// The key still fixes the order, so that no row is in two blocks.
	var order []string
	for _, k := range key {
		order = append(order, quote(k))
	}
	if len(order) > 0 {
		s += " ORDER BY " + strings.Join(order, ", ")
	}
	return s + " LIMIT " + strconv.Itoa(max(0, q.Limit)) + " OFFSET " + strconv.Itoa(max(0, q.Offset))
}

func quoteWith(mark string) func(string) string {
	return func(name string) string { return mark + strings.ReplaceAll(name, mark, mark+mark) + mark }
}

// closing ends what is running when the connection is closed.
type closing struct {
	done   context.Context
	cancel context.CancelFunc
}

func (c *closing) start() { c.done, c.cancel = context.WithCancel(context.Background()) }

// with is ctx, ending also when the connection closes.
func (c *closing) with(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.done, cancel)
	return ctx, func() { stop(); cancel() }
}

// reader is a connection for reading rows of one database. Counting has its
// own, so that a slow count never holds up the rows.
type reader struct {
	mu   sync.Mutex
	conn *pgx.Conn
}

type readerKey struct {
	database string
	counting bool
}

// read runs f on the reader for a database, cancelling on the server when ctx
// ends.
func (p *Postgres) read(ctx context.Context, key readerKey, f func(context.Context, *pgx.Conn) error) error {
	ctx, done := p.closing.with(ctx)
	defer done()

	p.readersMu.Lock()
	r := p.readers[key]
	if r == nil {
		r = &reader{}
		p.readers[key] = r
	}
	p.readersMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() != nil {
		return ErrCancelled
	}

	if r.conn == nil || r.conn.IsClosed() {
		config := p.config.Copy()
		if key.database != "" {
			config.Database = key.database
		}
		conn, err := pgx.ConnectConfig(ctx, config)
		if err != nil {
			return pgError(err)
		}
		r.conn = conn
	}

	// As in Run: pgx would drop the connection if its context ended, so it gets
	// one that never does, and ctx becomes a cancel sent to the server.
	background := context.WithoutCancel(ctx)
	sent := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(sent)
		_ = r.conn.PgConn().CancelRequest(background)
	})
	err := f(background, r.conn)
	if !stop() {
		<-sent // so a late cancel cannot hit the next read
	}
	if ctx.Err() != nil {
		return ErrCancelled
	}
	return pgError(err)
}

func pgTable(q TableQuery) string {
	quote := quoteWith(`"`)
	return quote(q.Schema) + "." + quote(q.Table)
}

// ReadRows reads one block of a table.
func (p *Postgres) ReadRows(ctx context.Context, q TableQuery) (Block, error) {
	var out Block
	err := p.read(ctx, readerKey{database: q.Database}, func(ctx context.Context, conn *pgx.Conn) error {
		out = Block{}
		key, err := pgPrimaryKey(ctx, conn, q.Schema, q.Table)
		if err != nil {
			return err
		}
		out.Key = key
		// ExecParams takes one statement only, and answers in text.
		result := conn.PgConn().ExecParams(ctx, q.statement("*", pgTable(q), quoteWith(`"`), key), nil, nil, nil, nil)
		fields := result.FieldDescriptions()
		var raw [][][]byte
		for result.NextRow() {
			row := make([][]byte, len(fields))
			for i, cell := range result.Values() {
				if cell != nil {
					row[i] = append([]byte{}, cell...) // the buffer is reused
				}
			}
			raw = append(raw, row)
		}
		fields = append([]pgconn.FieldDescription{}, fields...)
		if _, err := result.Close(); err != nil {
			return err
		}
		out.Columns = p.readerColumns(ctx, conn, fields)
		for _, cells := range raw {
			row := make([]Value, len(cells))
			for i, cell := range cells {
				row[i] = pgCell(out.Columns[i].Type, cell)
			}
			out.Rows = append(out.Rows, row)
		}
		return nil
	})
	return out, err
}

// pgPrimaryKey is the names of the key's columns, in order; none for a table
// without a key, and for a view.
func pgPrimaryKey(ctx context.Context, conn *pgx.Conn, schema, table string) ([]string, error) {
	var key []string
	err := conn.QueryRow(ctx, `SELECT `+names("i.indkey::int2[]", "i.indrelid", "WHERE k.ord <= i.indnkeyatts")+`
		FROM pg_index i WHERE i.indrelid = `+tableID+` AND i.indisprimary`, schema, table).Scan(&key)
	if err != nil && err != pgx.ErrNoRows {
		return nil, err
	}
	return key, nil
}

// readerColumns names the columns. Types of the user's own have different
// numbers in each database, so they are looked up on the connection that read.
func (p *Postgres) readerColumns(ctx context.Context, conn *pgx.Conn, fields []pgconn.FieldDescription) []Column {
	out := make([]Column, len(fields))
	for i, f := range fields {
		name, ok := p.typeName(f.DataTypeOID)
		if !ok {
			name = fmt.Sprintf("oid:%d", f.DataTypeOID)
			// Best effort: without it the number is shown and the value is
			// still the server's text.
			_ = conn.QueryRow(ctx, `SELECT format_type($1, NULL)`, f.DataTypeOID).Scan(&name)
		}
		out[i] = Column{Name: f.Name, Type: name, Numeric: numeric(pgValue(name, "0"))}
	}
	return out
}

func numeric(v Value) bool { return v.Kind == Int || v.Kind == Float || v.Kind == Decimal }

// CountRows counts the rows passing the filter, which can take a while.
func (p *Postgres) CountRows(ctx context.Context, q TableQuery) (int64, error) {
	var n int64
	err := p.read(ctx, readerKey{q.Database, true}, func(ctx context.Context, conn *pgx.Conn) error {
		result := conn.PgConn().ExecParams(ctx, q.statement("count(*)", pgTable(q), quoteWith(`"`), nil), nil, nil, nil, nil)
		var text string
		for result.NextRow() {
			text = string(result.Values()[0])
		}
		if _, err := result.Close(); err != nil {
			return err
		}
		var err error
		n, err = strconv.ParseInt(text, 10, 64)
		return err
	})
	return n, err
}

// read runs f on a connection that takes one statement at a time, and stops it
// with KILL QUERY when ctx ends.
func (m *MySQL) read(ctx context.Context, f func(context.Context, *sql.Conn) error) error {
	ctx, done := m.closing.with(ctx)
	defer done()
	if ctx.Err() != nil {
		return ErrCancelled
	}
	conn, err := m.readers.Conn(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ErrCancelled
		}
		return mysqlError(err)
	}
	defer conn.Close()
	var id int64
	if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id); err != nil {
		return mysqlError(err)
	}
	background := context.WithoutCancel(ctx)
	sent := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(sent)
		// A connection of its own: the pool may be closing under us.
		if killer, err := m.connector.Connect(background); err == nil {
			defer killer.Close()
			if s, err := killer.Prepare("KILL QUERY " + strconv.FormatInt(id, 10)); err == nil {
				_, _ = s.Exec(nil) //nolint:staticcheck // the plain driver interface
			}
		}
	})
	err = f(background, conn)
	if !stop() {
		<-sent
	}
	if ctx.Err() != nil {
		return ErrCancelled
	}
	return mysqlError(err)
}

func mysqlTable(q TableQuery) string {
	quote := quoteWith("`")
	if q.Database == "" {
		return quote(q.Table)
	}
	return quote(q.Database) + "." + quote(q.Table)
}

// mysqlPrimaryKey is the names of the key's columns, in order.
func mysqlPrimaryKey(ctx context.Context, conn *sql.Conn, database, table string) ([]string, error) {
	found, err := conn.QueryContext(ctx, `SELECT column_name FROM information_schema.key_column_usage
		WHERE table_schema = COALESCE(NULLIF(?, ''), DATABASE()) AND table_name = ? AND constraint_name = 'PRIMARY'
		ORDER BY ordinal_position`, database, table)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	var key []string
	for found.Next() {
		var name string
		if err := found.Scan(&name); err != nil {
			return nil, err
		}
		key = append(key, name)
	}
	return key, found.Err()
}

// ReadRows reads one block of a table.
func (m *MySQL) ReadRows(ctx context.Context, q TableQuery) (Block, error) {
	var out Block
	err := m.read(ctx, func(ctx context.Context, conn *sql.Conn) error {
		key, err := mysqlPrimaryKey(ctx, conn, q.Database, q.Table)
		if err != nil {
			return err
		}
		out.Key = key

		rows, err := conn.QueryContext(ctx, q.statement("*", mysqlTable(q), quoteWith("`"), key))
		if err != nil {
			return err
		}
		defer rows.Close()
		types, err := rows.ColumnTypes()
		if err != nil {
			return err
		}
		raw := make([]sql.RawBytes, len(types))
		targets := make([]any, len(types))
		for i, t := range types {
			targets[i] = &raw[i]
			name := t.DatabaseTypeName()
			out.Columns = append(out.Columns, Column{Name: t.Name(), Type: name, Numeric: numeric(mysqlValue(name, []byte("0")))})
		}
		for rows.Next() {
			if err := rows.Scan(targets...); err != nil {
				return err
			}
			row := make([]Value, len(raw))
			for i, cell := range raw {
				row[i] = mysqlValue(out.Columns[i].Type, cell)
			}
			out.Rows = append(out.Rows, row)
		}
		return rows.Err()
	})
	return out, err
}

// CountRows counts the rows passing the filter, which can take a while.
func (m *MySQL) CountRows(ctx context.Context, q TableQuery) (int64, error) {
	var n int64
	err := m.read(ctx, func(ctx context.Context, conn *sql.Conn) error {
		return conn.QueryRowContext(ctx, q.statement("count(*)", mysqlTable(q), quoteWith("`"), nil)).Scan(&n)
	})
	return n, err
}
