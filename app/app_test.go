package app

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"rowlark/db"
)

var users = Ref{Conn: "local-postgres", DB: "rowlark_test", Schema: "public", Name: "users", Kind: "Tables"}

var everything = Query{Limit: 500}

// The window's types assume a list is never null.
func noNil(t *testing.T, where string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.Slice:
		if v.IsNil() {
			t.Error(where, "is a nil slice")
		}
		for i := range v.Len() {
			noNil(t, where+"[]", v.Index(i))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			noNil(t, where+"."+v.Type().Field(i).Name, v.Field(i))
		}
	}
}

func TestListsAreNeverNull(t *testing.T) {
	s := New()
	check := func(name string, v any) { noNil(t, name, reflect.ValueOf(v)) }
	check("Home", s.Home())
	for _, c := range s.Home().Connections {
		w, err := s.Open(context.Background(), c.Name)
		if err != nil {
			t.Fatal(err)
		}
		check("Open", w)
	}
	check("Rows", s.Rows(context.Background(), users, everything))
	check("none", s.Rows(context.Background(), users, Query{Where: "plan = 'none'"}))
	check("Parts", s.Parts("Tables"))
	check("Structure", s.Structure(context.Background(), users, "Indexes"))
	check("Source", s.Source(context.Background(), Ref{Name: "v", Kind: "Views"}))
	check("Properties", s.Source(context.Background(), Ref{Name: "s", Kind: "Sequences"}))
	check("Run", s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "nonsense"))
	check("Results", s.Results("local-postgres", 1, 0, 10))
	for _, name := range s.Home().Connections {
		if err := s.Delete(name.Name); err != nil {
			t.Fatal(err)
		}
	}
	check("empty", s.Home())
}

// Wails logs call arguments, passwords included, at debug level.
func TestLoggerDropsDebug(t *testing.T) {
	var out bytes.Buffer
	log := Logger(&out)
	log.Debug("Binding call complete:", "args", "secret")
	log.Info("secret")
	if out.Len() != 0 {
		t.Fatal(out.String())
	}
	log.Error("broken")
	if !strings.Contains(out.String(), "broken") {
		t.Fatal("errors are lost")
	}
}

func TestRecent(t *testing.T) {
	s := New()
	h := s.Home()
	if h.Version != Version || h.Repository != Repository || len(h.Connections) != 12 || len(h.Recent) != 4 {
		t.Fatalf("%+v", h)
	}
	if h.Recent[0] != (Recent{"local-postgres", "2 minutes ago"}) {
		t.Fatal(h.Recent[0])
	}
	for _, name := range []string{"legacy-crm", "inventory"} {
		if _, err := s.Open(context.Background(), name); err != nil {
			t.Fatal(err)
		}
	}
	h = s.Home()
	if len(h.Recent) != recentLimit || h.Recent[0] != (Recent{"inventory", "Just now"}) || h.Recent[1].Name != "legacy-crm" {
		t.Fatal(h.Recent)
	}
	if _, err := s.Open(context.Background(), "nope"); err == nil {
		t.Fatal("opened a connection that does not exist")
	}
}

func TestOpenTree(t *testing.T) {
	w, err := New().Open(context.Background(), "local-mysql8")
	if err != nil {
		t.Fatal(err)
	}
	if w.Connection.Server != "MySQL 8.4" || w.Databases[0].Schemas[0].Name != "" ||
		w.Databases[0].Schemas[0].Folders[0].Objects[0] != (Object{"users", "200"}) {
		t.Fatalf("%+v", w)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	for d, want := range map[time.Duration]string{
		time.Second: "Just now", time.Minute: "1 minute ago", 2 * time.Minute: "2 minutes ago",
		time.Hour: "1 hour ago", 5 * time.Hour: "5 hours ago", day: "Yesterday", 3 * day: "3 days ago",
		8 * day: "Last week", 21 * day: "3 weeks ago", 90 * day: "17 Mar 2026",
	} {
		if got := ago(now.Add(-d), now); got != want {
			t.Error(d, got, want)
		}
	}
}

func TestEditCommitDiscard(t *testing.T) {
	s := New()
	if err := s.Edit(users, 0, 3, "gold", false); err != nil {
		t.Fatal(err)
	}
	p := s.Rows(context.Background(), users, everything)
	if p.Unsaved != 1 || p.Rows[0].Cells[3] != (Cell{Text: "gold", Edited: true, Was: "team"}) || s.Unsaved("local-postgres") != 1 {
		t.Fatalf("%+v", p.Rows[0])
	}
	if s.Unsaved("local-mysql8") != 0 {
		t.Fatal("another connection has these edits")
	}
	s.Discard(users)
	if s.Unsaved("local-postgres") != 0 {
		t.Fatal("not discarded")
	}

	// NULL only where the column allows it.
	if err := s.Edit(users, 0, 2, "", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(users, 0, 1, "", true); err == nil {
		t.Fatal("NULL in a NOT NULL column")
	}
	if res := s.Commit(context.Background(), users); res.Done != 1 || res.Failed {
		t.Fatal(res)
	}
	if v, err := s.Value(users, 0, 2); err != nil || v != (Cell{Null: true}) {
		t.Fatal(v, err)
	}
	if s.Commit(context.Background(), users).Done != 0 {
		t.Fatal("committed twice")
	}

	view := users
	view.Kind = "Views"
	if err := s.Edit(view, 0, 3, "x", false); err == nil {
		t.Fatal("edited a view")
	}
	for _, at := range [][2]int{{-1, 0}, {200, 0}, {0, -1}, {0, 7}} {
		if err := s.Edit(users, at[0], at[1], "x", false); err == nil {
			t.Fatal("edited", at)
		}
		if _, err := s.Value(users, at[0], at[1]); err == nil {
			t.Fatal("read", at)
		}
	}
	if _, err := s.InsertSQL(users, 999); err == nil {
		t.Fatal("no such row")
	}
}

func TestDisconnectDiscards(t *testing.T) {
	s := New()
	other := users
	other.Conn = "local-mysql8"
	for _, r := range []Ref{users, other} {
		if err := s.Edit(r, 0, 3, "x", false); err != nil {
			t.Fatal(err)
		}
	}
	s.Disconnect("local-postgres")
	if s.Unsaved("local-postgres") != 0 || s.Unsaved("local-mysql8") != 1 {
		t.Fatal("wrong edits discarded")
	}
}

func TestBlocksAndFilter(t *testing.T) {
	s := New()
	p := s.Rows(context.Background(), users, Query{Offset: 10, Limit: 5})
	if p.Total != 200 || p.Matched != 200 || len(p.Rows) != 5 {
		t.Fatal(p.Total, len(p.Rows))
	}
	// The id follows the row, so an edit lands on the row that was clicked.
	if v, err := s.Value(users, p.Rows[0].ID, 4); err != nil || v.Text != p.Rows[0].Cells[4].Text {
		t.Fatal(v, err)
	}
	if p.Columns[0] != (Column{Name: "id", Type: "bigint", Key: true, Numeric: true, Chars: 5}) {
		t.Fatalf("%+v", p.Columns[0])
	}
	p = s.Rows(context.Background(), users, Query{Where: "plan = 'pro'", Offset: 1000})
	if p.Matched != 80 || len(p.Rows) != 0 || p.Total != 200 {
		t.Fatal(p.Matched, len(p.Rows))
	}
	p = s.Rows(context.Background(), users, Query{Where: "nope = 1", Offset: -5})
	if p.Problem == "" || p.Matched != 200 || len(p.Rows) != 200 {
		t.Fatal(p.Problem, len(p.Rows))
	}
}

func TestLongValuesAreCutForTheGridOnly(t *testing.T) {
	s := New()
	long := strings.Repeat("é", 100_000)
	if err := s.Edit(users, 0, 1, long, false); err != nil {
		t.Fatal(err)
	}
	p := s.Rows(context.Background(), users, everything)
	if got := p.Rows[0].Cells[1].Text; got != strings.Repeat("é", maxCell)+"…" {
		t.Fatal(len(got))
	}
	if p.Columns[1].Chars != maxCell+1 {
		t.Fatal(p.Columns[1].Chars)
	}
	if v, err := s.Value(users, 0, 1); err != nil || v.Text != long {
		t.Fatal("the whole value is lost", err)
	}
}

func TestSQLWritten(t *testing.T) {
	s := New()
	if got := s.SelectSQL(users); got != "SELECT * FROM public.users LIMIT 100;" {
		t.Fatal(got)
	}
	mysql := Ref{Conn: "local-mysql8", DB: "rowlark_test", Name: "Order Items", Kind: "Tables"}
	if got := s.SelectSQL(mysql); got != "SELECT * FROM `Order Items` LIMIT 100;" {
		t.Fatal(got)
	}
	gone := Ref{Conn: "gone", Name: "A"}
	if got := s.SelectSQL(gone); got != `SELECT * FROM "A" LIMIT 100;` {
		t.Fatal(got)
	}
	insert, err := s.InsertSQL(users, 0)
	if err != nil || !strings.HasPrefix(insert, `INSERT INTO "users"`) {
		t.Fatal(insert, err)
	}
	if s.Warning("drop table x") == "" || s.Warning("select 1") != "" {
		t.Fatal("warning")
	}
}

func TestStructureAndSource(t *testing.T) {
	s := New()
	if len(s.Parts("Tables")) != 5 {
		t.Fatal(s.Parts("Tables"))
	}
	if p := s.Structure(context.Background(), users, "Columns"); len(p.Rows) != 7 || p.Columns[0].Name != "Column" {
		t.Fatalf("%+v", p)
	}
	view := s.Source(context.Background(), Ref{Schema: "public", Name: "active_users", Kind: "Views"})
	if !strings.HasPrefix(view.Text, "CREATE VIEW public.active_users") {
		t.Fatal(view.Text)
	}
	seq := s.Source(context.Background(), Ref{Name: "users_id_seq", Kind: "Sequences"})
	if seq.Text != "" || len(seq.Properties.Rows) == 0 {
		t.Fatalf("%+v", seq)
	}
}

func TestRun(t *testing.T) {
	s := New()
	if err := s.Edit(users, 0, 3, "staged", false); err != nil {
		t.Fatal(err)
	}
	r := s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "select * from users")
	if !r.Ran || r.Status != "200 rows (sample data)" || r.Page.Rows[0].Cells[3].Text == "staged" {
		t.Fatal("a query must show what is saved", r.Status)
	}
	if r := s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "select * from public.users limit 3"); len(r.Page.Rows) != 3 {
		t.Fatal(r.Status)
	}
	if r := s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "drop table users"); r.Ran || !strings.HasPrefix(r.Status, "Not run") {
		t.Fatal(r.Status)
	}
	if s.schemaOf("local-postgres", "rowlark_test", "refunds") != "billing" || s.schemaOf("local-postgres", "rowlark_test", "nope") != "" {
		t.Fatal("schema")
	}
}

func TestFormAndEdit(t *testing.T) {
	s := New()
	f, err := s.Form("local-postgres")
	if err != nil {
		t.Fatal(err)
	}
	if f != (Form{Engine: "PostgreSQL", Name: "local-postgres", Host: "127.0.0.1", Port: "5432", User: "rowlark", Database: "rowlark_test"}) {
		t.Fatalf("%+v", f)
	}
	if _, err := s.Form("nope"); err == nil {
		t.Fatal("no such connection")
	}
	if err := s.Edit(users, 0, 3, "staged", false); err != nil {
		t.Fatal(err)
	}

	f.Name = "local-mysql8"
	if _, err := s.Save("local-postgres", f); err == nil {
		t.Fatal("took another connection's name")
	}
	f.Name, f.Port = "renamed", "x"
	if _, err := s.Save("local-postgres", f); err == nil {
		t.Fatal("bad port saved")
	}
	f.Port, f.TLS, f.Database = "6000", "Require", "other"
	if name, err := s.Save("local-postgres", f); err != nil || name != "renamed" {
		t.Fatal(name, err)
	}
	got, err := s.Form("renamed")
	if err != nil || got.Port != "6000" || got.TLS != "Require" || got.Database != "other" {
		t.Fatalf("%+v %v", got, err)
	}
	if warehouse, _ := s.Form("analytics-warehouse"); warehouse.Database != "rowlark_test" {
		t.Fatal("renamed the database of another connection")
	}
	// Staged edits and the recent list follow the new name.
	if s.Unsaved("renamed") != 1 || s.Home().Recent[0].Name != "renamed" {
		t.Fatal("lost on rename")
	}
	// An empty name keeps the old one.
	got.Name = ""
	if name, err := s.Save("renamed", got); err != nil || name != "renamed" {
		t.Fatal(name, err)
	}
	if _, err := s.Save("nope", got); err == nil {
		t.Fatal("saved over nothing")
	}

	s.Delete("renamed")
	if s.Unsaved("renamed") != 0 || slices.ContainsFunc(s.Home().Recent, func(r Recent) bool { return r.Name == "renamed" }) {
		t.Fatal("remembered after delete")
	}
}

func TestAdd(t *testing.T) {
	s := New()
	f := Form{Engine: "PostgreSQL", Host: "db.example.com", Port: "5432", User: "app", Password: "pw"}
	name, err := s.Save("", f)
	if err != nil || name != "Local PostgreSQL" {
		t.Fatal(name, err)
	}
	w, err := s.Open(context.Background(), name)
	if err != nil || w.Connection.Address != "app@db.example.com:5432" || w.Databases[0].Name != "default" ||
		w.Databases[0].Schemas[0].Name != "public" {
		t.Fatalf("%+v %v", w, err)
	}
	if _, err := s.Save("", f); err == nil {
		t.Fatal("duplicate accepted")
	}
	f.Engine, f.Name, f.Database, f.User = "MySQL", "mine", "shop", ""
	if _, err := s.Save("", f); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Open(context.Background(), "mine"); w.Databases[0].Schemas[0].Name != "" || w.Connection.Address != "db.example.com:5432" {
		t.Fatalf("%+v", w)
	}
}

func TestTLSFollowsTheHost(t *testing.T) {
	for _, c := range []struct {
		chosen, host string
		want         db.TLSMode
	}{
		{"", "localhost", db.TLSDisable}, {"", " 127.0.0.1 ", db.TLSDisable}, {"", "::1", db.TLSDisable},
		{"", "db.example.com", db.TLSVerifyFull}, {"", "10.0.0.1", db.TLSVerifyFull},
		{"Off", "db.example.com", db.TLSDisable}, {"Require", "localhost", db.TLSRequire},
	} {
		if got := tlsFor(c.chosen, c.host); got != c.want {
			t.Error(c.chosen, c.host, got)
		}
	}
}

func TestFromURL(t *testing.T) {
	s := New()
	f, err := s.FromURL("postgres://alice:pw@db.example.com:6543/shop?sslmode=verify-full")
	if err != nil {
		t.Fatal(err)
	}
	if f.Host != "db.example.com" || f.Port != "6543" || f.User != "alice" || f.Password != "pw" || f.Database != "shop" || f.TLS != "Verify full" {
		t.Fatalf("%+v", f)
	}
	// An error is logged, so it must not repeat the password.
	for _, bad := range []string{"nonsense", "postgres://alice:zzsecret@host:notaport/x", "postgres://alice:zzsecret@h/x?sslmode=zz"} {
		_, err := s.FromURL(bad)
		if err == nil || strings.Contains(err.Error(), "zzsecret") {
			t.Error(bad, err)
		}
	}
}

func TestConnectionTest(t *testing.T) {
	s := New()
	f := Form{Engine: "PostgreSQL", Host: "127.0.0.1", Port: "1", Password: "zzsecret"}
	if err := s.Test(context.Background(), "", Form{}); err == nil {
		t.Fatal("tested nothing")
	}

	// The real dial: nothing listens on port 1.
	for _, engine := range []string{"PostgreSQL", "MySQL", "MariaDB"} {
		f.Engine = engine
		if err := s.Test(context.Background(), "", f); err == nil || strings.Contains(err.Error(), "zzsecret") {
			t.Fatal(engine, err)
		}
	}

	for _, want := range []error{nil, errors.New("refused")} {
		made := fakeServers(t, map[string]error{"ping": want})
		if err := s.Test(context.Background(), "", f); err != want {
			t.Fatal(err)
		}
		if d := (*made)[0]; d.password != "zzsecret" || !d.closed {
			t.Fatal("wrong password, or left open")
		}
	}
}
