package db

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Postgres is one connection to a PostgreSQL server.
//
// Queries use the simple protocol, where the server sends every value as text,
// exactly as psql would print it.
type Postgres struct {
	mu   sync.Mutex // one query at a time on conn
	conn *pgx.Conn
	busy atomic.Bool

	// meta is a second connection for browsing, so it never waits for a query
	// and a failed lookup cannot abort the user's open transaction.
	metaMu sync.Mutex
	meta   *pgx.Conn
	config *pgx.ConnConfig

	noticeMu sync.Mutex
	notices  []Notice

	types *pgtype.Map

	readersMu sync.Mutex
	readers   map[readerKey]*reader // for reading rows; see rows.go
	closing   closing

	sessionsMu sync.Mutex
	sessions   map[string]*Postgres // for the user's SQL in other databases
}

// postgresConfig translates Config into pgx's settings.
func postgresConfig(c Config, password string) (*pgx.ConnConfig, error) {
	if err := c.checkFiles(); err != nil {
		return nil, err
	}
	q := url.Values{"sslmode": {string(c.TLS)}, "application_name": {c.ApplicationName}}
	for key, v := range map[string]string{"sslrootcert": c.CACert, "sslcert": c.ClientCert, "sslkey": c.ClientKey} {
		if v != "" {
			q.Set(key, v)
		}
	}
	u := url.URL{Scheme: "postgres", User: url.User(c.User), Path: "/" + c.Database,
		Host: net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port))), RawQuery: q.Encode()}
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		return nil, fmt.Errorf("invalid connection settings: %w", err)
	}
	// Set after parsing so the password is never part of a URL or error text.
	cfg.Password = password
	cfg.ConnectTimeout = c.Timeout
	return cfg, nil
}

// ConnectPostgres opens a connection. The password comes from the OS keychain.
func ConnectPostgres(ctx context.Context, c Config, password string) (*Postgres, error) {
	cfg, err := postgresConfig(c, password)
	if err != nil {
		return nil, err
	}
	return openPostgres(ctx, cfg)
}

func openPostgres(ctx context.Context, cfg *pgx.ConnConfig) (*Postgres, error) {
	p := &Postgres{config: cfg, types: pgtype.NewMap(), readers: map[readerKey]*reader{}, sessions: map[string]*Postgres{}}
	p.closing.start()
	main := cfg.Copy()
	main.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) {
		p.noticeMu.Lock()
		defer p.noticeMu.Unlock()
		p.notices = append(p.notices, Notice{Severity: n.SeverityUnlocalized, Message: n.Message})
	}
	var err error
	if p.conn, err = pgx.ConnectConfig(ctx, main); err != nil {
		return nil, fmt.Errorf("connection failed: %w", err)
	}
	return p, nil
}

func (p *Postgres) Close() error {
	ctx := context.Background()
	p.closing.cancel() // stops what is still running
	p.sessionsMu.Lock()
	defer p.sessionsMu.Unlock()
	for _, s := range p.sessions {
		_ = s.Close()
	}
	p.readersMu.Lock()
	defer p.readersMu.Unlock()
	for _, r := range p.readers {
		r.mu.Lock()
		if r.conn != nil {
			_ = r.conn.Close(ctx)
		}
		r.mu.Unlock()
	}
	// The same order as Run, which looks types up while it holds mu.
	p.mu.Lock()
	defer p.mu.Unlock()
	p.metaMu.Lock()
	defer p.metaMu.Unlock()
	if p.meta != nil {
		_ = p.meta.Close(ctx)
	}
	return p.conn.Close(ctx)
}

// In opens a connection per database: a Postgres connection cannot change
// the database it is in.
func (p *Postgres) In(ctx context.Context, database string) (Session, error) {
	if p.closing.done.Err() != nil {
		return nil, errClosed
	}
	if database == "" || database == p.config.Database {
		return p, nil
	}
	p.sessionsMu.Lock()
	defer p.sessionsMu.Unlock()
	if s := p.sessions[database]; s != nil && !s.lost() {
		return s, nil
	}
	cfg := p.config.Copy()
	cfg.Database = database
	s, err := openPostgres(ctx, cfg)
	if err != nil {
		return nil, err
	}
	p.sessions[database] = s
	return s, nil
}

// lost reports a connection that has died. A busy one has not.
func (p *Postgres) lost() bool {
	if !p.mu.TryLock() {
		return false
	}
	defer p.mu.Unlock()
	return p.conn.IsClosed()
}

func (p *Postgres) Ping(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var version string
	err := p.conn.QueryRow(ctx, "SELECT version()").Scan(&version)
	return version, pgError(err)
}

func pgError(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	if pe.Code == "57014" { // query_canceled: the answer to our cancel
		return ErrCancelled
	}
	return &ServerError{Code: pe.Code, Message: pe.Message}
}

// Cancel asks the server, over a separate connection, to stop the query.
func (p *Postgres) Cancel(ctx context.Context) error {
	if !p.busy.Load() {
		return nil // a cancel sent now could hit the next query
	}
	return p.conn.PgConn().CancelRequest(ctx)
}

func (p *Postgres) TransactionState(context.Context) (TxState, error) {
	if !p.mu.TryLock() {
		return TxBusy, nil
	}
	defer p.mu.Unlock()
	switch p.conn.PgConn().TxStatus() { // reported by the server after each query
	case 'T':
		return TxOpen, nil
	case 'E':
		return TxAborted, nil
	}
	return TxIdle, nil
}

func (p *Postgres) takeNotices(b *batcher) error {
	p.noticeMu.Lock()
	notices := p.notices
	p.notices = nil
	p.noticeMu.Unlock()
	for _, n := range notices {
		if err := b.flush(); err != nil {
			return err
		}
		if err := b.emit(Event{Notice: &n}); err != nil {
			return err
		}
	}
	return nil
}

// Run streams the results of sql, which may hold several statements.
// Cancelling ctx cancels the query on the server and keeps the connection.
func (p *Postgres) Run(ctx context.Context, sql string, emit Emit) (summary Summary, err error) {
	ctx, done := p.closing.with(ctx)
	defer done()
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil {
		return summary, ErrCancelled
	}
	p.noticeMu.Lock()
	p.notices = nil
	p.noticeMu.Unlock()

	p.busy.Store(true)
	defer p.busy.Store(false)

	// pgx would drop the connection if its own context ended, so it gets a
	// context that never does, and ctx is turned into a server-side cancel.
	background := context.WithoutCancel(ctx)
	sent := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(sent)
		_ = p.conn.PgConn().CancelRequest(background)
	})
	defer func() {
		if !stop() {
			<-sent // so a late cancel cannot hit the next query
		}
	}()

	b := &batcher{emit: emit}
	results := p.conn.PgConn().Exec(background, sql)
	var emitErr error
	for emitErr == nil && results.NextResult() {
		reader := results.ResultReader()
		fields := reader.FieldDescriptions()
		var columns []Column
		if len(fields) > 0 {
			columns = p.columns(background, fields)
			emitErr = emit(Event{Columns: columns})
		}
		rows := int64(0)
		for emitErr == nil && reader.NextRow() {
			raw := reader.Values()
			row := make([]Value, len(raw))
			for i, cell := range raw {
				row[i] = pgCell(columns[i].Type, cell)
			}
			rows++
			summary.Returned++
			if emitErr = p.takeNotices(b); emitErr == nil {
				emitErr = b.add(row)
			}
		}
		if emitErr != nil {
			break
		}
		tag, closeErr := reader.Close()
		// Rows read before a failure are still good data: send them.
		if emitErr = b.flush(); emitErr == nil {
			emitErr = p.takeNotices(b)
		}
		if closeErr == nil && len(fields) == 0 {
			summary.Affected += tag.RowsAffected()
		}
	}
	if emitErr != nil {
		// The reader went away: stop the server, then drain what is left so
		// the connection is clean for the next query.
		_ = p.conn.PgConn().CancelRequest(background)
		_ = results.Close()
		return summary, emitErr
	}
	err = results.Close()
	if noticeErr := p.takeNotices(b); noticeErr != nil {
		return summary, noticeErr
	}
	return summary, pgError(err)
}

// metaConn returns the browsing connection, reopening it if it has died.
// The caller must hold metaMu.
func (p *Postgres) metaConn(ctx context.Context) (*pgx.Conn, error) {
	if p.meta != nil && p.meta.Ping(ctx) == nil {
		return p.meta, nil
	}
	conn, err := pgx.ConnectConfig(ctx, p.config.Copy())
	if err != nil {
		return nil, fmt.Errorf("connection failed: %w", err)
	}
	p.meta = conn
	return conn, nil
}

func query[T any](ctx context.Context, p *Postgres, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	p.metaMu.Lock()
	defer p.metaMu.Unlock()
	conn, err := p.metaConn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, pgError(err)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, pgError(err)
}

// columns names each result column, its type and where it came from. Lookups
// are best effort and made fresh each time, so renames are never stale.
func (p *Postgres) columns(ctx context.Context, fields []pgconn.FieldDescription) []Column {
	out := make([]Column, len(fields))
	var unknownTypes, tables []uint32
	for i, f := range fields {
		out[i] = Column{Name: f.Name, Type: fmt.Sprintf("oid:%d", f.DataTypeOID)}
		if name, ok := p.typeName(f.DataTypeOID); ok {
			out[i].Type = name
		} else {
			unknownTypes = append(unknownTypes, f.DataTypeOID)
		}
		if f.TableOID != 0 {
			tables = append(tables, f.TableOID)
		}
	}
	if len(unknownTypes) > 0 {
		type named struct {
			OID  uint32
			Name string
		}
		found, _ := query(ctx, p, pgx.RowToStructByPos[named],
			`SELECT t.oid, CASE WHEN t.typcategory = 'A' THEN e.typname::text || '[]' ELSE t.typname::text END
			 FROM pg_type t LEFT JOIN pg_type e ON e.oid = t.typelem WHERE t.oid = ANY($1)`, unknownTypes)
		for _, n := range found {
			for i, f := range fields {
				if f.DataTypeOID == n.OID {
					out[i].Type = n.Name
				}
			}
		}
	}
	if len(tables) > 0 {
		type attr struct {
			OID           uint32
			Schema, Table string
			Number        int16
			Column        string
		}
		found, _ := query(ctx, p, pgx.RowToStructByPos[attr],
			`SELECT c.oid, n.nspname::text, c.relname::text, a.attnum, a.attname::text
			 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			 JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
			 WHERE c.oid = ANY($1)`, tables)
		for _, a := range found {
			for i, f := range fields {
				if f.TableOID == a.OID && f.TableAttributeNumber == uint16(a.Number) {
					out[i].Origin = &Origin{a.Schema, a.Table, a.Column}
				}
			}
		}
	}
	return out
}

// typeName names built-in types in upper case ("INT4", "INT4[]").
func (p *Postgres) typeName(oid uint32) (string, bool) {
	t, ok := p.types.TypeForOID(oid)
	if !ok {
		return "", false
	}
	if element, isArray := strings.CutPrefix(t.Name, "_"); isArray {
		return strings.ToUpper(element) + "[]", true
	}
	return strings.ToUpper(t.Name), true
}

func pgCell(typ string, raw []byte) Value {
	if raw == nil {
		return Value{Kind: Null}
	}
	// A SQL_ASCII database can hold bytes that are not UTF-8: keep them exact.
	if !utf8.Valid(raw) {
		return Value{Kind: Bytes, Text: string(raw)}
	}
	v := pgValue(typ, string(raw))
	if v.Kind == Array {
		v.Text = string(raw) // the server's own writing of it
	}
	return v
}

// pgValue maps a type name and the server's text to a Value.
func pgValue(typ, text string) Value {
	unknown := Value{Kind: Unknown, Text: text}
	if element, ok := strings.CutSuffix(typ, "[]"); ok {
		// box separates elements with ';', which the reader does not handle.
		if element != "BOX" {
			if v, rest, ok := parseArray(element, text); ok && rest == "" {
				return v
			}
		}
		return unknown
	}
	switch typ {
	case "BOOL":
		if text == "t" || text == "f" {
			return Value{Kind: Bool, Text: text}
		}
	case "INT2", "INT4", "INT8", "OID":
		return Value{Kind: Int, Text: text}
	case "FLOAT4", "FLOAT8":
		return Value{Kind: Float, Text: text}
	case "NUMERIC":
		return Value{Kind: Decimal, Text: text}
	case "TEXT", "VARCHAR", "BPCHAR", "NAME", "CHAR":
		return Value{Kind: Text, Text: text}
	case "JSON", "JSONB":
		return Value{Kind: JSON, Text: text}
	case "BYTEA":
		if digits, ok := strings.CutPrefix(text, `\x`); ok {
			if b, err := hex.DecodeString(digits); err == nil {
				return Value{Kind: Bytes, Text: string(b)}
			}
		}
	case "TIMESTAMP", "TIMESTAMPTZ":
		return Value{Kind: Timestamp, Text: text}
	case "DATE":
		return Value{Kind: Date, Text: text}
	case "TIME", "TIMETZ":
		return Value{Kind: Time, Text: text}
	case "UUID":
		return Value{Kind: UUID, Text: text}
	}
	return unknown
}

// parseArray reads `{1,NULL,"a b",{...}}` from the start of s and returns what
// is left. ok is false for anything it cannot read safely.
func parseArray(element, s string) (v Value, rest string, ok bool) {
	s, ok = strings.CutPrefix(s, "{")
	if !ok {
		return v, s, false
	}
	v = Value{Kind: Array, Items: []Value{}}
	if after, empty := strings.CutPrefix(s, "}"); empty {
		return v, after, true
	}
	for {
		var item Value
		switch {
		case strings.HasPrefix(s, "{"):
			if item, s, ok = parseArray(element, s); !ok {
				return v, s, false
			}
		case strings.HasPrefix(s, `"`):
			var text strings.Builder
			i := 1
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					if i++; i == len(s) {
						return v, s, false
					}
				}
				text.WriteByte(s[i])
			}
			if i >= len(s) {
				return v, s, false
			}
			item, s = pgValue(element, text.String()), s[i+1:]
		default:
			end := strings.IndexAny(s, ",}")
			if end <= 0 {
				return v, s, false
			}
			// An unquoted NULL is a real NULL; a quoted "NULL" is text.
			if word := s[:end]; strings.EqualFold(word, "NULL") {
				item = Value{Kind: Null}
			} else {
				item = pgValue(element, word)
			}
			s = s[end:]
		}
		v.Items = append(v.Items, item)
		if after, more := strings.CutPrefix(s, ","); more {
			s = after
			continue
		}
		after, closed := strings.CutPrefix(s, "}")
		return v, after, closed
	}
}
