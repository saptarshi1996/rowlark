package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"rowlark/db"
)

// A table of 450 rows on the fake server.
func (s *server) ReadRows(_ context.Context, q db.TableQuery) (db.Block, error) {
	s.queries = append(s.queries, q)
	if err := s.fail["rows"]; err != nil {
		return db.Block{}, err
	}
	b := db.Block{Columns: []db.Column{{Name: "id", Type: "INT4", Numeric: true}, {Name: "note", Type: "TEXT"}, {Name: "raw", Type: "BYTEA"}}, Key: []string{"id"}}
	if s.keyless {
		b.Key = nil
	}
	for i := q.Offset; i < min(450, q.Offset+q.Limit); i++ {
		note := db.Value{Kind: db.Text, Text: fmt.Sprintf("it's %d", i)}
		switch i % 200 {
		case 1:
			note = db.Value{Kind: db.Null}
		case 2:
			note.Text = strings.Repeat("é", 1000)
		}
		b.Rows = append(b.Rows, []db.Value{{Kind: db.Int, Text: fmt.Sprint(i)}, note, {Kind: db.Bytes, Text: strings.Repeat("\xff", 300)}})
	}
	return b, nil
}

func (s *server) ApplyEdits(_ context.Context, q db.EditQuery) error {
	s.applied = append(s.applied, q)
	return s.fail["apply"]
}

func (s *server) ReadSQL(_ context.Context, q db.TableQuery) (string, error) {
	return fmt.Sprintf("SELECT * FROM events WHERE %q LIMIT %d;", q.Where, q.Limit), s.fail["readsql"]
}

func (s *server) EditSQL(_ context.Context, q db.EditQuery) ([]string, error) {
	out := []string{"BEGIN;"}
	for _, r := range q.Rows {
		out = append(out, fmt.Sprintf("UPDATE events SET %s WHERE %s;", r.Set[0].Column, r.Key[0].Text))
	}
	return append(out, "COMMIT;"), s.fail["editsql"]
}

func (s *server) CountRows(_ context.Context, q db.TableQuery) (int64, error) {
	s.queries = append(s.queries, q)
	return 450, s.fail["count"]
}

var events = Ref{Conn: "shop", DB: "shop", Schema: "billing", Name: "events", Kind: "Tables"}

// opened is a connected service, and the server it is connected to.
func opened(t *testing.T, engine string, fail map[string]error) (*Service, *server) {
	t.Helper()
	s := Load(settingsFile(t))
	made := fakeServers(t, fail)
	f := shop
	f.Engine = engine
	save(t, s, "", f)
	if _, err := s.Open(context.Background(), "shop"); err != nil {
		t.Fatal(err)
	}
	return s, (*made)[0]
}

func TestRowsFromAServer(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	ctx := context.Background()
	p := s.Rows(ctx, events, Query{Limit: 200})
	noNil(t, "Rows", reflect.ValueOf(p))
	// How many rows there are is not known from a full block.
	if p.Matched != -1 || p.Total != -1 || len(p.Rows) != 200 || !p.Editable || p.Problem != "" {
		t.Fatal(p.Matched, p.Total, len(p.Rows), p.Editable, p.Problem)
	}
	want := db.TableQuery{Database: "shop", Schema: "billing", Table: "events", Limit: 200}
	if d.queries[0] != want {
		t.Fatalf("%+v", d.queries[0])
	}
	if p.Columns[0] != (Column{Name: "id", Type: "INT4", Nullable: true, Key: true, Numeric: true, Chars: 2}) {
		t.Fatalf("%+v", p.Columns[0])
	}
	// Long values are cut for the grid only, and NULL is not text.
	if p.Rows[1].Cells[1] != (Cell{Null: true}) || p.Rows[2].Cells[1].Text != strings.Repeat("é", maxCell)+"…" {
		t.Fatal(p.Rows[1].Cells[1], len(p.Rows[2].Cells[1].Text))
	}
	if got := p.Rows[0].Cells[2].Text; got != `\x`+strings.Repeat("f", maxCell-2)+"…" {
		t.Fatal(len(got), got[:10])
	}

	// The short last block says where the table ends; widths do not jump.
	last := s.Rows(ctx, events, Query{Offset: 400, Limit: 200})
	if last.Matched != 450 || last.Rows[0].ID != 400 || !reflect.DeepEqual(last.Columns, p.Columns) {
		t.Fatal(last.Matched, last.Columns)
	}

	// The filter goes to the server as typed. There is no sort to send.
	s.Rows(ctx, events, Query{Where: "id > 1", Limit: 200})
	got := d.queries[len(d.queries)-1]
	if got.Where != "id > 1" || got.Limit != 200 {
		t.Fatalf("%+v", got)
	}
}

func TestValuesOfServerRows(t *testing.T) {
	s, _ := opened(t, "PostgreSQL", nil)
	ctx := context.Background()
	if _, err := s.Value(events, 0, 1); err == nil {
		t.Fatal("a value before any row was read")
	}
	s.Rows(ctx, events, Query{Limit: 200})
	s.Rows(ctx, events, Query{Offset: 200, Limit: 200})
	v, err := s.Value(events, 2, 1)
	if err != nil || v.Text != strings.Repeat("é", 1000) {
		t.Fatal("not the whole value", err)
	}
	if v, err := s.Value(events, 201, 1); err != nil || !v.Null {
		t.Fatal(v, err)
	}
	if v, err := s.Value(events, 0, 2); err != nil || v.Text != `\x`+strings.Repeat("ff", 300) {
		t.Fatal(len(v.Text), err)
	}
	for _, at := range [][2]int{{-1, 0}, {400, 0}, {0, -1}, {0, 3}} {
		if _, err := s.Value(events, at[0], at[1]); err == nil {
			t.Error("read", at)
		}
	}
	insert, err := s.InsertSQL(events, 0)
	want := `INSERT INTO "billing"."events" ("id", "note", "raw")` + "\n" + `VALUES ('0', 'it''s 0', '\x` + strings.Repeat("ff", 300) + `');`
	if err != nil || insert != want {
		t.Fatal(insert, err)
	}
	if insert, _ := s.InsertSQL(events, 1); !strings.Contains(insert, "'1', NULL,") {
		t.Fatal(insert)
	}
	if _, err := s.InsertSQL(events, 999); err == nil {
		t.Fatal("no such row")
	}

	// Another filter puts other rows at these positions.
	s.Rows(ctx, events, Query{Where: "id > 0", Offset: 200, Limit: 200})
	if _, err := s.Value(events, 0, 0); err == nil {
		t.Fatal("answered with a row of the old order")
	}
	s.CloseTable(events)
	if _, err := s.Value(events, 200, 0); err == nil {
		t.Fatal("kept after the tab closed")
	}
	if err := s.Edit(events, 0, 0, "x", false); err == nil {
		t.Fatal("edited a server row")
	}
}

func TestMySQLBytes(t *testing.T) {
	s, _ := opened(t, "MySQL", nil)
	r := events
	r.Schema = ""
	p := s.Rows(context.Background(), r, Query{Limit: 200})
	if !strings.HasPrefix(p.Rows[0].Cells[2].Text, "0xffff") {
		t.Fatal(p.Rows[0].Cells[2].Text[:10])
	}
	insert, err := s.InsertSQL(r, 0)
	if err != nil || !strings.HasPrefix(insert, "INSERT INTO `shop`.`events`") || !strings.Contains(insert, ", X'"+strings.Repeat("ff", 300)+"')") {
		t.Fatal(insert, err)
	}
}

func TestOnlyAFewBlocksAreKept(t *testing.T) {
	s, _ := opened(t, "PostgreSQL", nil)
	for i := range 20 {
		s.Rows(context.Background(), events, Query{Offset: i * 10, Limit: 10})
	}
	if n := len(s.fetched[key(events)].blocks); n != keptBlocks {
		t.Fatal(n)
	}
	// The ones nearest the last read stay.
	if _, err := s.Value(events, 195, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Value(events, 0, 0); err == nil {
		t.Fatal("kept the furthest")
	}
	s.Disconnect("shop")
	if len(s.fetched) != 0 {
		t.Fatal("kept after disconnecting")
	}
}

func TestCounting(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	ctx := context.Background()
	if n, err := s.Count(ctx, events, "id > 1"); err != nil || n != 450 || d.queries[0].Where != "id > 1" {
		t.Fatal(n, err)
	}
	s.Disconnect("shop")
	if _, err := s.Count(ctx, events, ""); err == nil {
		t.Fatal("counted without a connection")
	}
	if p := s.Rows(ctx, events, everything); !strings.Contains(p.Problem, "Not connected") {
		t.Fatal(p.Problem)
	}
	// The sample answers too.
	sample := New()
	if n, err := sample.Count(ctx, users, ""); err != nil || n != 200 {
		t.Fatal(n, err)
	}
	if n, err := sample.Count(ctx, users, "plan = 'pro'"); err != nil || n != 80 {
		t.Fatal(n, err)
	}
	if _, err := sample.Count(ctx, users, "nope = 1"); err == nil {
		t.Fatal("a bad filter")
	}
	if !sample.Rows(ctx, users, everything).Editable {
		t.Fatal("sample tables can be edited")
	}
}

func TestServerErrorsAreShownAsTheyAre(t *testing.T) {
	boom := &db.ServerError{Code: "42703", Message: `column "nope" does not exist`}
	s, _ := opened(t, "PostgreSQL", map[string]error{"rows": boom, "count": errors.New("gone")})
	p := s.Rows(context.Background(), events, everything)
	if p.Problem != boom.Message || len(p.Columns) != 0 {
		t.Fatal(p.Problem)
	}
	if _, err := s.Count(context.Background(), events, ""); err == nil {
		t.Fatal("no error")
	}
}

// The whole way through, against the real servers.
func TestRowsFromRealServers(t *testing.T) {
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
		r := Ref{Conn: engine, DB: "information_schema", Name: "SCHEMATA", Kind: "Views"}
		if engine == "PostgreSQL" {
			r = Ref{Conn: engine, DB: "rowlark_test", Schema: "pg_catalog", Name: "pg_database", Kind: "Tables"}
		}
		p := s.Rows(ctx, r, Query{Limit: 200})
		n, err := s.Count(ctx, r, "")
		if p.Problem != "" || len(p.Rows) == 0 || p.Matched != len(p.Rows) || err != nil || int(n) != len(p.Rows) {
			t.Fatal(engine, p.Problem, p.Matched, n, err)
		}
		s.Disconnect(engine)
	}
}

func (s *server) Structure(_ context.Context, o db.ObjectRef, part string) (db.Section, error) {
	s.objects = append(s.objects, o)
	if err := s.fail["structure"]; err != nil {
		return db.Section{}, err
	}
	if part == "Triggers" {
		return db.Section{Head: []string{"Name", "When"}, Rows: [][]string{}}, nil
	}
	return db.Section{Head: []string{"Column", "Type"}, Rows: [][]string{{"id", "integer"}, {"note", strings.Repeat("é", 1000)}}}, nil
}

func (s *server) Definition(_ context.Context, o db.ObjectRef) (db.Definition, error) {
	s.objects = append(s.objects, o)
	if err := s.fail["definition"]; err != nil {
		return db.Definition{}, err
	}
	switch o.Kind {
	case db.ViewObject:
		return db.Definition{SQL: "CREATE VIEW v AS SELECT 1"}, nil
	case db.SequenceObject:
		return db.Definition{Properties: db.Section{Head: []string{"Property", "Value"}, Rows: [][]string{{"Start", "5"}}}}, nil
	}
	return db.Definition{}, nil // an aggregate, say
}
