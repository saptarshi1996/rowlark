package db

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

// MySQL is one connection to a MySQL or MariaDB server. The driver leaves the
// session's settings alone, so the user's SQL means what it does in `mysql`.
type MySQL struct {
	mu      sync.Mutex
	pool    *sql.DB   // used for the main connection and for cancel
	conn    *sql.Conn // the one connection the user's SQL runs on
	id      int64
	busy    atomic.Bool
	version string

	connector driver.Connector
	readers   *sql.DB // one statement at a time, for reading rows; see rows.go
	closing   closing

	config     *mysql.Config
	timeout    time.Duration
	sessionsMu sync.Mutex
	sessions   map[string]*MySQL // for the user's SQL in other databases
}

// MariaDB reports whether the server says it is MariaDB.
func (m *MySQL) MariaDB() bool { return strings.Contains(strings.ToLower(m.version), "mariadb") }

func mysqlTLS(c Config) (*tls.Config, error) {
	if c.TLS == TLSDisable {
		return nil, nil
	}
	t := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if c.CACert != "" {
		pem, err := os.ReadFile(c.CACert)
		if err != nil {
			return nil, err
		}
		t.RootCAs = x509.NewCertPool()
		if !t.RootCAs.AppendCertsFromPEM(pem) {
			return nil, errors.New("the CA certificate file holds no certificate")
		}
	}
	if c.ClientCert != "" || c.ClientKey != "" {
		pair, err := tls.LoadX509KeyPair(c.ClientCert, c.ClientKey)
		if err != nil {
			return nil, fmt.Errorf("client certificate: %w", err)
		}
		t.Certificates = []tls.Certificate{pair}
	}
	switch c.TLS {
	case TLSPrefer, TLSRequire: // encrypt, but accept any certificate
		t.InsecureSkipVerify = true
	case TLSVerifyCA: // check the signer, not the host name
		roots := t.RootCAs
		t.InsecureSkipVerify = true
		t.VerifyConnection = func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errors.New("the server sent no certificate")
			}
			opts := x509.VerifyOptions{Roots: roots, Intermediates: x509.NewCertPool()}
			for _, cert := range s.PeerCertificates[1:] {
				opts.Intermediates.AddCert(cert)
			}
			_, err := s.PeerCertificates[0].Verify(opts)
			return err
		}
	case TLSVerifyFull:
	default:
		return nil, fmt.Errorf("unknown TLS mode %q", c.TLS)
	}
	return t, nil
}

func mysqlConfig(c Config, password string) (*mysql.Config, error) {
	if err := c.checkFiles(); err != nil {
		return nil, err
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.DBName = c.User, password, c.Database
	cfg.Net, cfg.Addr = "tcp", net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port)))
	cfg.Timeout = c.Timeout
	cfg.MultiStatements = true
	var err error
	if cfg.TLS, err = mysqlTLS(c); err != nil {
		return nil, err
	}
	cfg.AllowFallbackToPlaintext = c.TLS == TLSPrefer
	return cfg, cfg.Apply(mysql.Charset("utf8mb4", ""))
}

// ConnectMySQL opens a connection to MySQL or MariaDB.
func ConnectMySQL(ctx context.Context, c Config, password string) (*MySQL, error) {
	cfg, err := mysqlConfig(c, password)
	if err != nil {
		return nil, err
	}
	return openMySQL(ctx, cfg, c.Timeout)
}

func openMySQL(ctx context.Context, cfg *mysql.Config, timeout time.Duration) (*MySQL, error) {
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	single := cfg.Clone()
	single.MultiStatements = false
	readers, err := mysql.NewConnector(single)
	if err != nil {
		return nil, err
	}
	m := &MySQL{pool: sql.OpenDB(connector), connector: readers, readers: sql.OpenDB(readers),
		config: cfg, timeout: timeout, sessions: map[string]*MySQL{}}
	m.readers.SetMaxOpenConns(4)
	m.closing.start()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if m.conn, err = m.pool.Conn(ctx); err == nil {
		err = m.conn.QueryRowContext(ctx, "SELECT VERSION(), CONNECTION_ID()").Scan(&m.version, &m.id)
	}
	if err != nil {
		_ = m.Close()
		return nil, fmt.Errorf("connection failed: %w", err)
	}
	return m, nil
}

func (m *MySQL) Close() error {
	m.closing.cancel() // stops what is still running
	m.sessionsMu.Lock()
	defer m.sessionsMu.Unlock()
	for _, s := range m.sessions {
		_ = s.Close()
	}
	_ = m.readers.Close()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != nil {
		_ = m.conn.Close()
	}
	return m.pool.Close()
}

// In opens a connection per database, as Postgres must, so that a tab of one
// database never runs in another because of what was done elsewhere.
func (m *MySQL) In(ctx context.Context, database string) (Session, error) {
	if m.closing.done.Err() != nil {
		return nil, errClosed
	}
	if database == "" || database == m.config.DBName {
		return m, nil
	}
	m.sessionsMu.Lock()
	defer m.sessionsMu.Unlock()
	if s := m.sessions[database]; s != nil && !s.lost(ctx) {
		return s, nil
	}
	cfg := m.config.Clone()
	cfg.DBName = database
	s, err := openMySQL(ctx, cfg, m.timeout)
	if err != nil {
		return nil, err
	}
	m.sessions[database] = s
	return s, nil
}

// lost reports a connection that has died. A busy one has not.
func (m *MySQL) lost(ctx context.Context) bool {
	if !m.mu.TryLock() {
		return false
	}
	defer m.mu.Unlock()
	return m.conn.PingContext(ctx) != nil
}

func (m *MySQL) Ping(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.version, m.conn.PingContext(ctx)
}

func mysqlError(err error) error {
	var me *mysql.MySQLError
	if !errors.As(err, &me) {
		return err
	}
	if me.Number == 1317 { // query execution was interrupted (KILL QUERY)
		return ErrCancelled
	}
	return &ServerError{Code: string(me.SQLState[:]), Message: me.Message}
}

// Cancel sends KILL QUERY over a second connection.
func (m *MySQL) Cancel(ctx context.Context) error {
	if !m.busy.Load() {
		return nil
	}
	_, err := m.pool.ExecContext(ctx, "KILL QUERY "+strconv.FormatInt(m.id, 10))
	return mysqlError(err)
}

// TransactionState: no variable says "a transaction is open", but RELEASE
// SAVEPOINT of a savepoint just made fails (error 1305) outside one.
func (m *MySQL) TransactionState(ctx context.Context) (TxState, error) {
	if !m.mu.TryLock() {
		return TxBusy, nil
	}
	defer m.mu.Unlock()
	_, err := m.conn.ExecContext(ctx, "SAVEPOINT rowlark_tx_probe; RELEASE SAVEPOINT rowlark_tx_probe")
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1305 {
		return TxIdle, nil
	}
	return TxOpen, mysqlError(err)
}

// Run streams the results of sql. Cancelling ctx stops it with KILL QUERY, so
// the connection and its session survive.
func (m *MySQL) Run(ctx context.Context, query string, emit Emit) (summary Summary, err error) {
	ctx, done := m.closing.with(ctx)
	defer done()
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return summary, ErrCancelled
	}
	m.busy.Store(true)
	defer m.busy.Store(false)

	background := context.WithoutCancel(ctx)
	sent := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(sent)
		_ = m.Cancel(background)
	})
	defer func() {
		if !stop() {
			<-sent
		}
	}()

	rows, err := m.conn.QueryContext(background, query)
	if err != nil {
		return summary, mysqlError(err)
	}
	defer rows.Close()
	b := &batcher{emit: emit}
	// abandon stops the server before rows.Close drains what is left.
	abandon := func(err error) (Summary, error) {
		_ = m.Cancel(background)
		return summary, err
	}
	sawColumns := false
	for {
		types, err := rows.ColumnTypes()
		if err != nil {
			return summary, mysqlError(err)
		}
		if len(types) > 0 {
			sawColumns = true
			columns := make([]Column, len(types))
			for i, t := range types {
				columns[i] = Column{Name: t.Name(), Type: t.DatabaseTypeName()}
			}
			if err := emit(Event{Columns: columns}); err != nil {
				return abandon(err)
			}
			raw := make([]sql.RawBytes, len(types))
			targets := make([]any, len(types))
			for i := range raw {
				targets[i] = &raw[i]
			}
			for rows.Next() {
				if err := rows.Scan(targets...); err != nil {
					return abandon(err)
				}
				row := make([]Value, len(raw))
				for i, cell := range raw {
					row[i] = mysqlValue(columns[i].Type, cell)
				}
				summary.Returned++
				if err := b.add(row); err != nil {
					return abandon(err)
				}
			}
		}
		if err := b.flush(); err != nil {
			return abandon(err)
		}
		if !rows.NextResultSet() {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return summary, mysqlError(err)
	}
	if err := rows.Close(); err != nil {
		return summary, mysqlError(err)
	}
	// database/sql gives no affected count for Query, so ask the server. Both it
	// and the warnings are only known for the last statement, and what reads
	// them erases them (ROW_COUNT() after SHOW WARNINGS is -1, and on MySQL a
	// SELECT clears the warnings). GET DIAGNOSTICS changes neither, so the count
	// is taken first and read last.
	if !sawColumns {
		if _, err := m.conn.ExecContext(background, "GET DIAGNOSTICS @rowlark_rows = ROW_COUNT"); err != nil {
			return summary, mysqlError(err)
		}
	}
	if err := m.warnings(background, emit); err != nil {
		return summary, err
	}
	if !sawColumns {
		err = m.conn.QueryRowContext(background, "SELECT GREATEST(@rowlark_rows, 0)").Scan(&summary.Affected)
	}
	return summary, mysqlError(err)
}

// warnings hands over what the server said about the last statement, as it is
// written, with the error number so it can be looked up.
func (m *MySQL) warnings(ctx context.Context, emit Emit) error {
	rows, err := m.conn.QueryContext(ctx, "SHOW WARNINGS")
	if err != nil {
		return mysqlError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var level, code, message string
		if err := rows.Scan(&level, &code, &message); err != nil {
			return mysqlError(err)
		}
		n := Notice{Severity: strings.ToUpper(level), Message: message + " (" + code + ")"}
		if err := emit(Event{Notice: &n}); err != nil {
			return err
		}
	}
	return mysqlError(rows.Err())
}

// mysqlValue maps the driver's type name and the value's bytes to a Value.
func mysqlValue(typ string, raw []byte) Value {
	if raw == nil {
		return Value{Kind: Null}
	}
	text := string(raw) // copies: raw is reused for the next row
	switch typ {
	case "BIT", "GEOMETRY":
		return Value{Kind: Bytes, Text: text}
	case "BINARY", "VARBINARY", "TINYBLOB", "BLOB", "MEDIUMBLOB", "LONGBLOB":
		if looksLikeText(text) {
			return Value{Kind: Text, Text: text}
		}
		return Value{Kind: Bytes, Text: text}
	}
	if !utf8.ValidString(text) {
		return Value{Kind: Bytes, Text: text}
	}
	// The library reads YEAR as a number, so "0000" arrives as "0", and
	// writing "0" back would store 2000. YEAR is always four digits.
	if typ == "YEAR" && text == "0" {
		text = "0000"
	}
	kind := Unknown // includes YEAR: "0000" must not become the number 0
	switch strings.TrimPrefix(typ, "UNSIGNED ") {
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "BIGINT":
		kind = Int
	case "FLOAT", "DOUBLE":
		kind = Float
	case "DECIMAL":
		kind = Decimal
	case "CHAR", "VARCHAR", "TINYTEXT", "TEXT", "MEDIUMTEXT", "LONGTEXT", "ENUM", "SET":
		kind = Text
	case "JSON":
		kind = JSON
	case "DATETIME", "TIMESTAMP":
		kind = Timestamp
	case "DATE":
		kind = Date
	case "TIME":
		kind = Time
	}
	return Value{Kind: kind, Text: text}
}

// looksLikeText: valid UTF-8 with no control characters except tab and newlines.
func looksLikeText(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool {
		return (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || (r >= 0x7f && r <= 0x9f)
	}) < 0
}

var (
	_ Driver = (*Postgres)(nil)
	_ Driver = (*MySQL)(nil)
)
