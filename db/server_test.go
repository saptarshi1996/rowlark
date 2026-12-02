package db

// These tests need the Docker servers. Run them with ROWLARK_DB_TESTS=1.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func needServers(t *testing.T) {
	if os.Getenv("ROWLARK_DB_TESTS") == "" {
		t.Skip("set ROWLARK_DB_TESTS=1 with the Docker servers running")
	}
}

type result struct {
	columns []Column
	rows    [][]Value
	notices []Notice
	batches []int
}

func run(t *testing.T, d Driver, sql string) result {
	t.Helper()
	r, _, err := tryRun(d, sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return r
}

func tryRun(d Driver, sql string) (r result, s Summary, err error) {
	s, err = d.Run(ctx, sql, func(e Event) error {
		switch {
		case e.Columns != nil:
			r.columns = e.Columns
		case e.Notice != nil:
			r.notices = append(r.notices, *e.Notice)
		default:
			r.rows = append(r.rows, e.Rows...)
			r.batches = append(r.batches, len(e.Rows))
		}
		return nil
	})
	return r, s, err
}

func postgres(t *testing.T, port uint16) *Postgres {
	t.Helper()
	p, err := ConnectPostgres(ctx, NewConfig("127.0.0.1", port, "rowlark", "rowlark_test"), "rowlark")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

func mysqlAt(t *testing.T, port uint16) *MySQL {
	t.Helper()
	m, err := ConnectMySQL(ctx, NewConfig("127.0.0.1", port, "rowlark", "rowlark_test"), "rowlark")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	return m
}

var pgPorts = []uint16{54314, 54315, 54316, 54317}
var myPorts = []uint16{33080, 33090, 33106}

// literal writes a value back as SQL text; the server casts it to the column.
func literal(v Value) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	switch v.Kind {
	case Null:
		return "NULL"
	case Bytes:
		return quote(fmt.Sprintf(`\x%x`, v.Text))
	case Array:
		return quote(arrayText(v))
	}
	return quote(v.Text)
}

func arrayText(v Value) string {
	parts := make([]string, len(v.Items))
	for i, item := range v.Items {
		switch item.Kind {
		case Null:
			parts[i] = "NULL"
		case Array:
			parts[i] = arrayText(item)
		default:
			parts[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(item.Text) + `"`
		}
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func TestPostgresGoldenRoundTrip(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		p := postgres(t, port)
		run(t, p, `CREATE TYPE pg_temp.mood AS ENUM ('sad','ok','happy');
		CREATE TEMP TABLE golden (id int, b bool, i2 int2, i8 int8, f4 float4, f8 float8, n numeric,
		  t text, c char(5), by bytea, j json, jb jsonb, d date, tm time, tz timetz, ts timestamp, tstz timestamptz,
		  u uuid, iv interval, ia int4[], ta text[], e pg_temp.mood, ea pg_temp.mood[], ip inet, o oid, m money, r int4range);
		CREATE TEMP TABLE golden_copy (LIKE golden);
		INSERT INTO golden VALUES
		 (1,true,7,1234567890123,1.5,0.1,0.10,'hello','ab','\xdeadbeef','{"a": 1}','{"a": 1}','2026-11-24','13:45:10.123456',
		  '13:45:10+05:30','2026-11-24 13:45:10','2026-11-24 13:45:10.123456+00','a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11',
		  '1 year 2 mons 3 days','{{1,2},{3,4}}','{"a b","c,d"}','ok','{sad,happy}','192.168.0.1/24',4294967295,'$1,234.56','[1,10)'),
		 (2,false,-32768,-9223372036854775808,'-Infinity','NaN','12345678901234567890.123456789012345678901234567890',
		  E'line1\nline2 \\ "q" ''s'' 😀 ñ','x','\x00ff00','[1,   2.0,  {"b":1}]','{"b": 1}','infinity','24:00:00',
		  '23:59:59.999999-14:00','-infinity','2026-03-29 01:30:00+00','ffffffff-ffff-ffff-ffff-ffffffffffff',
		  '-1 days','{NULL,1}','{NULL,"NULL","with \"quote\"",""}','happy','{NULL,ok}','::1',0,'-$0.01','empty');
		INSERT INTO golden (id) VALUES (3)`)
		first := run(t, p, "SELECT * FROM golden ORDER BY id")
		if len(first.rows) != 3 {
			t.Fatal(port, len(first.rows))
		}
		var tuples []string
		for _, row := range first.rows {
			var cells []string
			for _, cell := range row {
				cells = append(cells, literal(cell))
			}
			tuples = append(tuples, "("+strings.Join(cells, ",")+")")
		}
		run(t, p, "INSERT INTO golden_copy VALUES "+strings.Join(tuples, ","))
		second := run(t, p, "SELECT * FROM golden_copy ORDER BY id")
		if !reflect.DeepEqual(first.rows, second.rows) {
			t.Fatalf("%d: values changed on write back\n%+v\n%+v", port, first.rows, second.rows)
		}
		cell := func(row int, name string) Value {
			i := slices.IndexFunc(first.columns, func(c Column) bool { return c.Name == name })
			return first.rows[row][i]
		}
		for _, want := range []struct {
			row  int
			name string
			v    Value
		}{
			{0, "n", v(Decimal, "0.10")}, {0, "c", v(Text, "ab   ")}, {0, "by", v(Bytes, "\xde\xad\xbe\xef")},
			{0, "tstz", v(Timestamp, "2026-11-24 13:45:10.123456+00")}, {1, "i8", v(Int, "-9223372036854775808")},
			{1, "j", v(JSON, `[1,   2.0,  {"b":1}]`)}, {1, "e", v(Unknown, "happy")}, {2, "t", Value{Kind: Null}},
		} {
			if got := cell(want.row, want.name); !reflect.DeepEqual(got, want.v) {
				t.Errorf("%d %s: %+v", port, want.name, got)
			}
		}
		types := map[string]string{}
		for _, c := range first.columns {
			types[c.Name] = c.Type
		}
		if types["e"] != "mood" || types["ea"] != "mood[]" || types["ia"] != "INT4[]" {
			t.Error(types)
		}
	}
}

func TestPostgresQueries(t *testing.T) {
	needServers(t)
	p := postgres(t, 54317)
	if version, err := p.Ping(ctx); err != nil || !strings.HasPrefix(version, "PostgreSQL") {
		t.Fatal(version, err)
	}
	r := run(t, p, "SELECT generate_series(1, 2500)")
	if !slices.Equal(r.batches, []int{1000, 1000, 500}) {
		t.Fatal(r.batches)
	}
	if r = run(t, p, "SELECT 1 AS a WHERE false"); len(r.columns) != 1 {
		t.Fatal("no headers for an empty result")
	}
	_, s, err := tryRun(p, "CREATE TEMP TABLE w (a int); INSERT INTO w VALUES (1),(2); UPDATE w SET a = 3")
	if err != nil || s.Affected != 4 {
		t.Fatal(s, err)
	}
	r = run(t, p, "DO $$ BEGIN RAISE NOTICE 'hi'; END $$")
	if len(r.notices) != 1 || r.notices[0].Message != "hi" {
		t.Fatal(r.notices)
	}
	// Rows before a failure are delivered; the error is the server's own.
	r, _, err = tryRun(p, "SELECT 10 / (3 - g) FROM generate_series(1, 5) g")
	var se *ServerError
	if !errors.As(err, &se) || se.Code != "22012" || len(r.rows) != 2 {
		t.Fatal(len(r.rows), err)
	}
	state := func(want TxState) {
		t.Helper()
		if got, err := p.TransactionState(ctx); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	state(TxIdle)
	run(t, p, "BEGIN")
	state(TxOpen)
	tryRun(p, "SELECT nope")
	state(TxAborted)
	run(t, p, "ROLLBACK")

	// A reader that gives up stops the query and leaves the connection usable.
	stop := errors.New("stop")
	if _, err := p.Run(ctx, "SELECT generate_series(1, 5000000)", func(e Event) error {
		if e.Rows != nil {
			return stop
		}
		return nil
	}); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	run(t, p, "SELECT 1")
}

func cancelTests(t *testing.T, d Driver, sleep string) {
	t.Helper()
	if err := d.Cancel(ctx); err != nil {
		t.Fatal("cancel while idle", err)
	}
	done := make(chan error)
	go func() {
		_, _, err := tryRun(d, sleep)
		done <- err
	}()
	time.Sleep(500 * time.Millisecond)
	if s, _ := d.TransactionState(ctx); s != TxBusy {
		t.Error("not busy", s)
	}
	if err := d.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	// MySQL's SLEEP() reports an interruption by returning 1, not an error.
	if err := <-done; err != nil && !errors.Is(err, ErrCancelled) {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := d.Run(short, sleep, func(Event) error { return nil })
	if time.Since(start) > 5*time.Second || (err != nil && !errors.Is(err, ErrCancelled)) {
		t.Fatal(time.Since(start), err)
	}
	if _, err := d.Run(short, "SELECT 1", func(Event) error { return nil }); !errors.Is(err, ErrCancelled) {
		t.Fatal("ran with a finished context", err)
	}
	run(t, d, "SELECT 1")
}

func TestCancel(t *testing.T) {
	needServers(t)
	cancelTests(t, postgres(t, 54317), "SELECT pg_sleep(20)")
	for _, port := range myPorts {
		cancelTests(t, mysqlAt(t, port), "SELECT SLEEP(20)")
	}
}

func TestPostgresBrowsing(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		p := postgres(t, port)
		run(t, p, `DROP SCHEMA IF EXISTS gotest CASCADE; CREATE SCHEMA gotest;
		CREATE TABLE gotest.parent (id int PRIMARY KEY);
		CREATE TABLE gotest."Child" (id serial PRIMARY KEY, parent_id int NOT NULL REFERENCES gotest.parent ON DELETE CASCADE, note text DEFAULT 'x');
		CREATE INDEX child_idx ON gotest."Child" (parent_id) INCLUDE (note)`)
		dbs, err := p.Databases(ctx)
		schemas, err2 := p.Schemas(ctx)
		tables, err3 := p.Tables(ctx, "gotest")
		if errors.Join(err, err2, err3) != nil || !slices.Contains(dbs, "rowlark_test") || !slices.Contains(schemas, "gotest") || len(tables) != 2 {
			t.Fatal(dbs, schemas, tables, err, err2, err3)
		}
		d, err := p.Describe(ctx, "gotest", "Child")
		if err != nil || len(d.Columns) != 3 || !slices.Equal(d.PrimaryKey, []string{"id"}) {
			t.Fatal(d, err)
		}
		if !slices.Equal(d.Indexes[1].Columns, []string{"parent_id"}) {
			t.Fatal("INCLUDE column listed as key", d.Indexes[1])
		}
		if fk := d.ForeignKeys[0]; fk.OnDelete != "CASCADE" || fk.RefTable != "parent" || fk.OnUpdate != "NO ACTION" {
			t.Fatal(fk)
		}
		var se *ServerError
		if _, err := p.Describe(ctx, "gotest", "missing"); !errors.As(err, &se) {
			t.Fatal(err)
		}
		r := run(t, p, `SELECT note AS n, 1 FROM gotest."Child"`)
		if o := r.columns[0].Origin; o == nil || *o != (Origin{"gotest", "Child", "note"}) || r.columns[1].Origin != nil {
			t.Fatal(r.columns)
		}
		// A rename must not leave a stale origin behind.
		run(t, p, `ALTER TABLE gotest."Child" RENAME note TO memo`)
		if r = run(t, p, `SELECT memo FROM gotest."Child"`); r.columns[0].Origin.Column != "memo" {
			t.Fatal("stale origin")
		}
		// A dead browsing connection is replaced.
		run(t, p, "SELECT pg_terminate_backend("+fmt.Sprint(p.meta.PgConn().PID())+")")
		if _, err := p.Schemas(ctx); err != nil {
			t.Fatal("not reconnected", err)
		}
		run(t, p, "DROP SCHEMA gotest CASCADE")
	}
}

func TestPostgresTLS(t *testing.T) {
	needServers(t)
	certs, _ := filepath.Abs("../.test-certs")
	c := NewConfig("localhost", 54326, "rowlark", "rowlark_test")
	c.CACert = filepath.Join(certs, "ca.crt")
	connect := func() error {
		p, err := ConnectPostgres(ctx, c, "rowlark")
		if err == nil {
			p.Close()
		}
		return err
	}
	for _, mode := range []TLSMode{TLSPrefer, TLSRequire, TLSVerifyCA, TLSVerifyFull} {
		c.TLS = mode
		if err := connect(); err != nil {
			t.Error(mode, err)
		}
	}
	c.Host = "127.0.0.1" // the certificate is only for "localhost"
	if err := connect(); err == nil {
		t.Error("verify-full accepted the wrong host name")
	}
	c.TLS = TLSVerifyCA
	if err := connect(); err != nil {
		t.Error("verify-ca checks only the signer", err)
	}
	c.User, c.ClientCert, c.ClientKey = "rowlark_cert", filepath.Join(certs, "client.crt"), filepath.Join(certs, "client.key")
	if err := connect(); err != nil {
		t.Error("client certificate", err)
	}
}

func TestConnectErrors(t *testing.T) {
	needServers(t)
	c := NewConfig("127.0.0.1", 54317, "rowlark", "rowlark_test")
	if _, err := ConnectPostgres(ctx, c, "wrong"); err == nil {
		t.Fatal("postgres accepted a wrong password")
	}
	c.Port = 33080
	if _, err := ConnectMySQL(ctx, c, "wrong"); err == nil {
		t.Fatal("mysql accepted a wrong password")
	}
}

func TestMySQL(t *testing.T) {
	needServers(t)
	for _, port := range myPorts {
		m := mysqlAt(t, port)
		if version, err := m.Ping(ctx); err != nil || version == "" || m.MariaDB() != (port == 33106) {
			t.Fatal(version, err)
		}
		// The session must be left as the server set it up.
		r := run(t, m, "SELECT @@SESSION.sql_mode = @@GLOBAL.sql_mode, @@SESSION.time_zone = @@GLOBAL.time_zone")
		if r.rows[0][0].Text != "1" || r.rows[0][1].Text != "1" {
			t.Error(port, "session changed", r.rows[0])
		}
		run(t, m, `CREATE TEMPORARY TABLE golden (id int, bu bigint unsigned, i bigint, n decimal(40,20), f double, fl float,
		  t text, vb varchar(20) COLLATE utf8mb4_bin, bin varbinary(4), y year, d date, tm time(6), dt datetime(6), j json, e enum('a','b'));
		CREATE TEMPORARY TABLE golden_copy LIKE golden;
		INSERT INTO golden VALUES (1, 18446744073709551615, -9223372036854775808, '0.10', 0.1, 1.5, 'emoji 😀 "q"', 'Ab',
		  x'00ff', 0000, '2026-11-24', '-838:59:59', '2026-03-29 02:30:00.123456', '{"a": 1}', 'b');
		INSERT INTO golden (id) VALUES (2);
		INSERT INTO golden (id, f, fl) VALUES (3, 1.7976931348623157e308, -3.40282e38), (4, 5e-324, 1.17549e-38)`)
		first := run(t, m, "SELECT * FROM golden ORDER BY id")
		var tuples []string
		for _, row := range first.rows {
			var cells []string
			for _, cell := range row {
				switch cell.Kind {
				case Null:
					cells = append(cells, "NULL")
				case Bytes:
					cells = append(cells, fmt.Sprintf("x'%x'", cell.Text))
				default:
					cells = append(cells, "'"+strings.NewReplacer(`\`, `\\`, "'", "''").Replace(cell.Text)+"'")
				}
			}
			tuples = append(tuples, "("+strings.Join(cells, ",")+")")
		}
		run(t, m, "INSERT INTO golden_copy VALUES "+strings.Join(tuples, ","))
		second := run(t, m, "SELECT * FROM golden_copy ORDER BY id")
		if !reflect.DeepEqual(first.rows, second.rows) {
			t.Fatalf("%d: changed\n%+v\n%+v", port, first.rows, second.rows)
		}
		got := first.rows[0]
		for i, want := range map[int]Value{1: v(Int, "18446744073709551615"), 3: v(Decimal, "0.10000000000000000000"),
			7: v(Text, "Ab"), 8: v(Bytes, "\x00\xff"), 9: v(Unknown, "0000"), 11: v(Time, "-838:59:59.000000"),
			12: v(Timestamp, "2026-03-29 02:30:00.123456")} {
			if !reflect.DeepEqual(got[i], want) {
				t.Errorf("%d column %s (%s): %+v", port, first.columns[i].Name, first.columns[i].Type, got[i])
			}
		}
		run(t, m, `CREATE TEMPORARY TABLE w (a int)`)
		if _, s, err := tryRun(m, "INSERT INTO w VALUES (1),(2)"); err != nil || s.Affected != 2 {
			t.Fatal(s, err)
		}
		r = run(t, m, "WITH RECURSIVE g(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM g WHERE n < 999) SELECT * FROM g, (SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3) x")
		if !slices.Equal(r.batches, []int{1000, 1000, 997}) {
			t.Fatal(r.batches)
		}
		state := func(want TxState) {
			t.Helper()
			if got, err := m.TransactionState(ctx); err != nil || got != want {
				t.Fatal(got, err)
			}
		}
		state(TxIdle)
		run(t, m, "BEGIN")
		state(TxOpen)
		run(t, m, "ROLLBACK")
		var se *ServerError
		if _, _, err := tryRun(m, "SELECT nope"); !errors.As(err, &se) || se.Code != "42S22" {
			t.Fatal(err)
		}
		if _, _, err := tryRun(m, "SELECT 1; SELECT nope"); !errors.As(err, &se) {
			t.Fatal("error in a later statement was lost", err)
		}
		stop := errors.New("stop")
		for _, when := range []bool{true, false} {
			_, err := m.Run(ctx, "SELECT * FROM golden", func(e Event) error {
				if (e.Columns != nil) == when {
					return stop
				}
				return nil
			})
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
		}
		run(t, m, "SELECT 1")
	}
}
