package app

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"rowlark/db"
)

func (s *server) In(_ context.Context, database string) (db.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.in = append(s.in, database)
	return s, s.fail["in"]
}

func (s *server) TransactionState(context.Context) (db.TxState, error) {
	return s.state, s.fail["state"]
}

// Run acts out what the first word of sql asks for.
func (s *server) Run(ctx context.Context, sql string, emit db.Emit) (db.Summary, error) {
	columns := []db.Column{{Name: "id", Type: "INT4"}, {Name: "raw", Type: "BYTEA"}}
	rows := func(from, n int) [][]db.Value {
		var out [][]db.Value
		for i := from; i < from+n; i++ {
			out = append(out, []db.Value{{Kind: db.Int, Text: fmt.Sprint(i)}, {Kind: db.Bytes, Text: strings.Repeat("\xff", 300)}})
		}
		return out
	}
	send := func(events ...db.Event) error {
		for _, e := range events {
			if err := emit(e); err != nil {
				return err
			}
		}
		return nil
	}
	switch strings.Fields(sql)[0] {
	case "select":
		err := send(db.Event{Columns: columns}, db.Event{Rows: rows(0, 1000)}, db.Event{Rows: rows(1000, 1000)}, db.Event{Rows: rows(2000, 500)})
		return db.Summary{Returned: 2500}, err
	case "two":
		err := send(db.Event{Columns: columns}, db.Event{Rows: rows(0, 3)}, db.Event{Columns: columns[:1]}, db.Event{Rows: [][]db.Value{{{Kind: db.Null}}}})
		return db.Summary{Returned: 4}, err
	case "update":
		return db.Summary{Affected: 3}, nil
	case "create":
		return db.Summary{}, send(db.Event{Notice: &db.Notice{Severity: "NOTICE", Message: "already there"}})
	case "noisy":
		for range 500 {
			_ = send(db.Event{Notice: &db.Notice{Severity: "NOTICE", Message: "again"}})
		}
		return db.Summary{}, nil
	case "stuck":
		if err := send(db.Event{Columns: columns}); err != nil {
			return db.Summary{}, err
		}
		s.started <- true
		<-ctx.Done()
		return db.Summary{}, db.ErrCancelled
	case "sleep":
		if err := send(db.Event{Columns: columns}, db.Event{Rows: rows(0, 10)}); err != nil {
			return db.Summary{}, err
		}
		s.started <- true
		<-ctx.Done()
		return db.Summary{Returned: 10}, db.ErrCancelled
	}
	return db.Summary{}, &db.ServerError{Code: "42601", Message: `syntax error at or near "` + sql + `"`}
}

func ran(s *Service, tab int, sql string) Result {
	return s.Run(context.Background(), "shop", "shop", tab, sql)
}

func TestRunOnAServer(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	r := ran(s, 1, "select")
	noNil(t, "Run", reflect.ValueOf(r))
	if !r.Ran || r.Failed || !strings.HasPrefix(r.Status, "2500 rows · ") || r.Transaction != "" {
		t.Fatal(r.Ran, r.Failed, r.Status, r.Transaction)
	}
	if r.Page.Matched != 2500 || len(r.Page.Rows) != maxBlock || r.Page.Editable || r.Page.Columns[0] != (Column{Name: "id", Type: "INT4", Chars: 2}) {
		t.Fatal(r.Page.Matched, len(r.Page.Rows), r.Page.Columns)
	}
	if got := r.Page.Rows[0].Cells[1].Text; got != `\x`+strings.Repeat("f", maxCell-2)+"…" {
		t.Fatal(got)
	}
	if len(d.in) != 1 || d.in[0] != "shop" {
		t.Fatal("ran in", d.in)
	}
	p := s.Results("shop", 1, 2400, 200)
	if len(p.Rows) != 100 || p.Rows[0].ID != 2400 || p.Rows[0].Cells[0].Text != "2400" || p.Matched != 2500 {
		t.Fatal(len(p.Rows), p.Matched)
	}
	if v, err := s.ResultValue("shop", 1, 7, 1); err != nil || v.Text != `\x`+strings.Repeat("ff", 300) {
		t.Fatal(err)
	}
	for _, at := range [][2]int{{-1, 0}, {2500, 0}, {0, -1}, {0, 2}} {
		if _, err := s.ResultValue("shop", 1, at[0], at[1]); err == nil {
			t.Error("read", at)
		}
	}
	if n := len(s.Results("shop", 1, 9999, -1).Rows); n != 0 {
		t.Fatal(n)
	}
	s.CloseResult("shop", 1)
	if len(s.Results("shop", 1, 0, 10).Rows) != 0 {
		t.Fatal("kept after the tab closed")
	}
}

// A huge result is read to the end, so that what the statement does is done,
// but only the start of it is held.
func TestOnlyTheStartOfAHugeResultIsKept(t *testing.T) {
	s, _ := opened(t, "PostgreSQL", nil)
	rows, size := keptRows, keptBytes
	t.Cleanup(func() { keptRows, keptBytes = rows, size })
	keptRows = 1500
	if r := ran(s, 1, "select"); r.Page.Matched != 1500 || !strings.HasPrefix(r.Status, "First 1500 of 2500 rows · ") {
		t.Fatal(r.Page.Matched, r.Status)
	}
	keptRows, keptBytes = rows, 40_000
	r := ran(s, 1, "select")
	if r.Page.Matched < 50 || r.Page.Matched > 150 || !strings.HasPrefix(r.Status, "First ") {
		t.Fatal(r.Page.Matched, r.Status)
	}
}

func TestWhatRunningSays(t *testing.T) {
	s, d := opened(t, "MySQL", nil)
	if r := ran(s, 1, "two"); !r.Ran || r.Page.Matched != 1 || len(r.Page.Columns) != 1 || !r.Page.Rows[0].Cells[0].Null || !strings.HasSuffix(r.Status, "last of 2 results") {
		t.Fatal(r.Status, r.Page)
	}
	if r := ran(s, 1, "update"); r.Ran || !strings.HasPrefix(r.Status, "Done · 3 rows changed · ") || len(s.Results("shop", 1, 0, 10).Rows) != 0 {
		t.Fatal(r.Status)
	}
	if r := ran(s, 1, "create"); !strings.HasPrefix(r.Status, "Done · ") || strings.Contains(r.Status, "changed") || len(r.Notices) != 1 || r.Notices[0] != "NOTICE: already there" {
		t.Fatal(r.Status, r.Notices)
	}
	if r := ran(s, 1, "noisy"); len(r.Notices) != keptNotices {
		t.Fatal(len(r.Notices))
	}
	if r := ran(s, 1, "oops"); r.Ran || !r.Failed || r.Status != `syntax error at or near "oops"` {
		t.Fatal(r.Status)
	}
	for state, want := range map[db.TxState]string{db.TxOpen: "open", db.TxAborted: "aborted", db.TxBusy: "", db.TxIdle: ""} {
		d.state = state
		if r := ran(s, 1, "update"); r.Transaction != want {
			t.Error(state, r.Transaction)
		}
	}
	d.fail = map[string]error{"state": context.DeadlineExceeded}
	d.state = db.TxOpen
	if r := ran(s, 1, "update"); r.Transaction != "" {
		t.Error("guessed", r.Transaction)
	}
	d.fail = map[string]error{"in": &db.ServerError{Message: "permission denied for database"}}
	if r := ran(s, 1, "update"); !r.Failed || r.Status != "permission denied for database" {
		t.Fatal(r.Status)
	}
	s.Disconnect("shop")
	if r := ran(s, 1, "update"); !r.Failed || !strings.HasPrefix(r.Status, "Not connected") {
		t.Fatal(r.Status)
	}
}

// begin starts a query that does not end by itself.
func begin(s *Service, d *server, tab int) chan Result {
	done := make(chan Result)
	go func() { done <- ran(s, tab, "sleep") }()
	<-d.started
	return done
}

func TestStopping(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	done := begin(s, d, 1)
	// A second query would only wait for the first, and could not be stopped.
	if r := ran(s, 2, "update"); r.Ran || !strings.Contains(r.Status, "still running") {
		t.Fatal(r.Status)
	}
	if r := s.Run(context.Background(), "shop", "analytics", 3, "update"); r.Failed {
		t.Fatal("another database is free", r.Status)
	}
	s.Stop("shop", 9) // no such query
	s.Stop("shop", 1)
	r := <-done
	if !r.Ran || r.Page.Matched != 10 || !strings.HasPrefix(r.Status, "Cancelled after ") || !strings.HasSuffix(r.Status, "10 rows read") {
		t.Fatal(r.Status, r.Page.Matched)
	}
	if r := ran(s, 2, "update"); r.Failed {
		t.Fatal("still busy", r.Status)
	}
}

// Cancelled before any row arrived is not the same as a query with no rows.
func TestStoppingBeforeAnyRow(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	done := make(chan Result)
	go func() { done <- ran(s, 1, "stuck") }()
	<-d.started
	s.Stop("shop", 1)
	if r := <-done; r.Ran || r.Failed || !strings.HasPrefix(r.Status, "Cancelled after ") {
		t.Fatal(r.Ran, r.Failed, r.Status)
	}
}

func TestClosingStopsQueries(t *testing.T) {
	for name, stop := range map[string]func(*testing.T, *Service){
		"tab":        func(_ *testing.T, s *Service) { s.CloseResult("shop", 1) },
		"disconnect": func(_ *testing.T, s *Service) { s.Disconnect("shop") },
		"rename": func(t *testing.T, s *Service) {
			f := shop
			f.Name = "store"
			save(t, s, "shop", f)
		},
	} {
		s, d := opened(t, "PostgreSQL", nil)
		done := begin(s, d, 1)
		stop(t, s)
		<-done
		if len(s.running) != 0 || len(s.output) != 0 {
			t.Error(name, "kept", len(s.running), len(s.output))
		}
	}
}

func TestSampleStops(t *testing.T) {
	New().Stop("local-postgres", 1)
}

// The whole way through, against the real servers.
func TestRunOnRealServers(t *testing.T) {
	if os.Getenv("ROWLARK_DB_TESTS") == "" {
		t.Skip("set ROWLARK_DB_TESTS=1")
	}
	s := Load(settingsFile(t))
	ctx := context.Background()
	for engine, port := range map[string]string{"PostgreSQL": "54316", "MySQL": "33080", "MariaDB": "33106"} {
		f := Form{Engine: engine, Name: engine, Host: "127.0.0.1", Port: port, User: "rowlark", Password: "rowlark", Database: "rowlark_test"}
		save(t, s, "", f)
		if _, err := s.Open(ctx, engine); err != nil {
			t.Fatal(engine, err)
		}
		do := func(sql string) Result { return s.Run(ctx, engine, "rowlark_test", 1, sql) }
		if r := do("CREATE TEMPORARY TABLE run_me (a int)"); r.Failed {
			t.Fatal(engine, r.Status)
		}
		do("BEGIN")
		if r := do("INSERT INTO run_me VALUES (1), (2)"); r.Transaction != "open" || !strings.HasPrefix(r.Status, "Done · 2 rows changed") {
			t.Fatal(engine, r.Status, r.Transaction)
		}
		do("ROLLBACK")
		if r := do("SELECT count(*) FROM run_me"); !r.Ran || r.Transaction != "" || r.Page.Rows[0].Cells[0].Text != "0" {
			t.Fatal(engine, r.Status, r.Transaction)
		}
		if r := do("SELECT nope"); !r.Failed {
			t.Fatal(engine, r.Status)
		}
		s.Disconnect(engine)
	}
}

func TestHowLongAndHowMany(t *testing.T) {
	if took(2500*time.Millisecond) != "2.5 s" || took(7*time.Millisecond) != "7 ms" || rowCount(1) != "1 row" {
		t.Fatal(took(2500*time.Millisecond), rowCount(1))
	}
	var none *output
	if _, err := none.value(0, 0); err == nil {
		t.Fatal("a value of nothing")
	}
	one := &output{columns: []db.Column{{Name: "a"}}, rows: [][]db.Value{{{Kind: db.Null}}}}
	if v, err := one.value(0, 0); err != nil || !v.Null {
		t.Fatal(v, err)
	}
}
