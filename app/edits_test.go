package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rowlark/db"
)

var ctx = context.Background()

// rowsOf loads the first block of the fake server's table, as the window would.
func rowsOf(t *testing.T, s *Service, r Ref) Page {
	t.Helper()
	p := s.Rows(ctx, r, Query{Limit: 200})
	if p.Problem != "" {
		t.Fatal(p.Problem)
	}
	return p
}

func TestServerEditsAreKeptByKey(t *testing.T) {
	s, _ := opened(t, "PostgreSQL", nil)
	p := rowsOf(t, s, events)
	if !p.Editable || p.ReadOnly != "" || !p.Columns[0].Key || p.Columns[1].Key || !p.Columns[1].Nullable {
		t.Fatalf("%+v", p.Columns)
	}

	if err := s.Edit(events, 5, 1, "new note", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(events, 6, 1, "", true); err != nil {
		t.Fatal(err)
	}
	p = rowsOf(t, s, events)
	if p.Unsaved != 2 || s.Unsaved("shop") != 2 {
		t.Fatal("unsaved", p.Unsaved, s.Unsaved("shop"))
	}
	if c := p.Rows[5].Cells[1]; c != (Cell{Text: "new note", Edited: true, Was: "it's 5"}) {
		t.Errorf("%+v", c)
	}
	if c := p.Rows[6].Cells[1]; c != (Cell{Null: true, Edited: true, Was: "it's 6"}) {
		t.Errorf("%+v", c)
	}
	// An edited NULL knows it was not NULL, and the other way round.
	if err := s.Edit(events, 1, 1, "was null", false); err != nil {
		t.Fatal(err)
	}
	if c := rowsOf(t, s, events).Rows[1].Cells[1]; !c.WasNull || c.Text != "was null" {
		t.Errorf("%+v", c)
	}

	// The whole value is read back as edited, not as the server has it.
	if v, err := s.Value(events, 5, 1); err != nil || v != (Cell{Text: "new note", Edited: true}) {
		t.Error(v, err)
	}
	if v, err := s.Value(events, 7, 1); err != nil || v.Edited || v.Text != "it's 7" {
		t.Error(v, err)
	}

	// Another filter and the same rows elsewhere in the blocks: still edited.
	other := s.Rows(ctx, events, Query{Where: "id > 0", Offset: 0, Limit: 200})
	if other.Unsaved != 3 || !other.Rows[5].Cells[1].Edited {
		t.Error("edits were lost with the filter", other.Unsaved)
	}

	// Setting a cell back to what it was is no edit; Revert takes one back.
	if err := s.Edit(events, 5, 1, "it's 5", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Revert(events, 6, 1); err != nil {
		t.Fatal(err)
	}
	if p = rowsOf(t, s, events); p.Unsaved != 1 || p.Rows[5].Cells[1].Edited || p.Rows[6].Cells[1].Edited {
		t.Error("not taken back", p.Unsaved)
	}
	if err := s.Revert(events, 5, 1); err != nil { // nothing to take back
		t.Error(err)
	}
	s.Discard(events)
	if s.Unsaved("shop") != 0 || rowsOf(t, s, events).Rows[1].Cells[1].Edited {
		t.Error("not discarded")
	}
}

func TestServerEditsRefuseWhatCannotBeEdited(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	rowsOf(t, s, events)
	for name, err := range map[string]error{
		"binary":      s.Edit(events, 0, 2, "ff", false),
		"no such col": s.Edit(events, 0, 9, "x", false),
		"not loaded":  s.Edit(events, 9999, 1, "x", false),
		"revert gone": s.Revert(events, 9999, 1),
		"revert col":  s.Revert(events, 0, 9),
	} {
		if err == nil {
			t.Error(name, "was allowed")
		}
	}
	view := events
	view.Kind = "Views"
	rowsOf(t, s, view)
	if err := s.Edit(view, 0, 1, "x", false); err == nil || !strings.Contains(err.Error(), "only tables") {
		t.Error("a view", err)
	}

	d.keyless = true
	s.CloseTable(events)
	p := rowsOf(t, s, events)
	if p.Editable || p.ReadOnly != "this table has no primary key" {
		t.Errorf("%v %q", p.Editable, p.ReadOnly)
	}
	if err := s.Edit(events, 0, 1, "x", false); !errors.Is(err, errNoKey) {
		t.Error("no key", err)
	}
	if s.Unsaved("shop") != 0 {
		t.Error("staged without a key")
	}
	// A view has no key and nothing to say about it.
	if p := rowsOf(t, s, view); p.Editable || p.ReadOnly != "" {
		t.Errorf("%v %q", p.Editable, p.ReadOnly)
	}
}

func TestCommitSendsOneTransactionByKey(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	rowsOf(t, s, events)
	if res := s.Commit(ctx, events); res.Done != 0 || res.Failed || len(d.applied) != 0 {
		t.Fatal("nothing staged", res)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Edit(events, 5, 1, "a", false))
	must(s.Edit(events, 7, 1, "", true))
	must(s.Edit(events, 5, 1, "a again", false)) // the same cell, edited twice
	must(s.Edit(events, 0, 0, "100", false))     // a key can be edited

	res := s.Commit(ctx, events)
	if res.Done != 3 || res.Failed || res.Row != -1 {
		t.Fatalf("%+v", res)
	}
	want := db.EditQuery{Database: "shop", Schema: "billing", Table: "events", Rows: []db.RowEdit{
		{Key: []db.CellText{{Column: "id", Text: "5"}}, Set: []db.CellText{{Column: "note", Text: "a again"}}},
		{Key: []db.CellText{{Column: "id", Text: "7"}}, Set: []db.CellText{{Column: "note", Null: true}}},
		{Key: []db.CellText{{Column: "id", Text: "0"}}, Set: []db.CellText{{Column: "id", Text: "100"}}},
	}}
	if len(d.applied) != 1 || !equalEdits(d.applied[0], want) {
		t.Fatalf("%+v", d.applied)
	}
	if s.Unsaved("shop") != 0 || rowsOf(t, s, events).Unsaved != 0 {
		t.Error("still staged after saving")
	}
}

func equalEdits(a, b db.EditQuery) bool {
	if a.Database != b.Database || a.Schema != b.Schema || a.Table != b.Table || len(a.Rows) != len(b.Rows) {
		return false
	}
	for i := range a.Rows {
		if len(a.Rows[i].Key) != len(b.Rows[i].Key) || len(a.Rows[i].Set) != len(b.Rows[i].Set) {
			return false
		}
		for j := range a.Rows[i].Key {
			if a.Rows[i].Key[j] != b.Rows[i].Key[j] {
				return false
			}
		}
		for j := range a.Rows[i].Set {
			if a.Rows[i].Set[j] != b.Rows[i].Set[j] {
				return false
			}
		}
	}
	return true
}

func TestRefusedCommitKeepsTheEdits(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	rowsOf(t, s, events)
	if err := s.Edit(events, 5, 1, "a", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(events, 7, 1, "b", false); err != nil {
		t.Fatal(err)
	}

	// The server names the column: that cell is blamed.
	refusal := &db.ServerError{Code: "23502", Message: `null value in column "note" violates not-null constraint`}
	d.fail = map[string]error{"apply": &db.ApplyError{Row: 1, Column: "note", Err: refusal}}
	res := s.Commit(ctx, events)
	if !res.Failed || res.Done != 0 || res.Message != refusal.Message || res.Row != 7 || res.Col != 1 {
		t.Fatalf("%+v", res)
	}
	if s.Unsaved("shop") != 2 || !rowsOf(t, s, events).Rows[7].Cells[1].Edited {
		t.Error("the edits were lost")
	}

	// It does not: a row with one edit leaves no doubt which cell.
	d.fail = map[string]error{"apply": &db.ApplyError{Row: 0, Err: refusal}}
	if res := s.Commit(ctx, events); res.Row != 5 || res.Col != 1 {
		t.Fatalf("%+v", res)
	}

	// The row is no longer loaded, or the failure is not about a row.
	s.CloseTable(events)
	if res := s.Commit(ctx, events); res.Row != -1 || res.Col != -1 || !res.Failed {
		t.Fatalf("%+v", res)
	}
	d.fail = map[string]error{"apply": &db.ApplyError{Row: -1, Err: refusal}}
	if res := s.Commit(ctx, events); res.Row != -1 || res.Message != refusal.Message {
		t.Fatalf("%+v", res)
	}
	d.fail = map[string]error{"apply": errors.New("connection reset")}
	if res := s.Commit(ctx, events); res.Message != "connection reset" || res.Row != -1 {
		t.Fatalf("%+v", res)
	}
	d.fail = map[string]error{"apply": &db.ApplyError{Row: 40, Err: refusal}} // out of range
	if res := s.Commit(ctx, events); res.Row != -1 {
		t.Fatalf("%+v", res)
	}

	// Once the server agrees, everything goes at once.
	d.fail = nil
	if res := s.Commit(ctx, events); res.Done != 2 || res.Failed {
		t.Fatalf("%+v", res)
	}
}

func TestCommitWithoutAConnection(t *testing.T) {
	s, _ := opened(t, "PostgreSQL", nil)
	rowsOf(t, s, events)
	if err := s.Edit(events, 5, 1, "a", false); err != nil {
		t.Fatal(err)
	}
	live := s.live["shop"]
	delete(s.live, "shop")
	if res := s.Commit(ctx, events); !res.Failed || !strings.HasPrefix(res.Message, "Not connected") {
		t.Fatalf("%+v", res)
	}
	if _, err := s.Review(ctx, events, ""); err == nil {
		t.Error("reviewed without a connection")
	}
	s.live["shop"] = live
	// Leaving the connection drops what was staged on it.
	s.Disconnect("shop")
	if s.Unsaved("shop") != 0 || len(s.staged) != 0 {
		t.Error("edits kept after disconnecting")
	}
}

func TestReviewShowsWhatWillBeSent(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	rowsOf(t, s, events)
	r, err := s.Review(ctx, events, "id > 1")
	if err != nil || r.Title != "SQL that reads these rows" || !strings.Contains(r.SQL, `"id > 1"`) || !strings.Contains(r.SQL, "LIMIT 1000") {
		t.Fatalf("%+v %v", r, err)
	}
	if err := s.Edit(events, 5, 1, "a", false); err != nil {
		t.Fatal(err)
	}
	r, err = s.Review(ctx, events, "")
	if err != nil || r.Title != "Commit will send 1 statement in one transaction" || r.SQL != "BEGIN;\n\nUPDATE events SET note WHERE 5;\n\nCOMMIT;" {
		t.Fatalf("%+v %v", r, err)
	}
	if err := s.Edit(events, 7, 1, "b", false); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Review(ctx, events, ""); !strings.HasPrefix(r.Title, "Commit will send 2 statements") {
		t.Error(r.Title)
	}
	d.fail = map[string]error{"editsql": errors.New("gone"), "readsql": errors.New("gone")}
	if _, err := s.Review(ctx, events, ""); err == nil {
		t.Error("edit sql")
	}
	s.Discard(events)
	if _, err := s.Review(ctx, events, ""); err == nil {
		t.Error("read sql")
	}
}

func TestSampleReviewAndRevert(t *testing.T) {
	s := New()
	r, err := s.Review(ctx, users, "plan = 'pro'")
	if err != nil || !strings.Contains(r.SQL, "SELECT * FROM") || !strings.Contains(r.SQL, "plan = 'pro'") {
		t.Fatalf("%+v %v", r, err)
	}
	if r, _ := s.Review(ctx, users, ""); strings.Contains(r.SQL, "WHERE") {
		t.Error(r.SQL)
	}
	if err := s.Edit(users, 0, 3, "gold", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(users, 1, 3, "gold", false); err != nil {
		t.Fatal(err)
	}
	r, err = s.Review(ctx, users, "")
	if err != nil || r.Title != "Commit will send 2 statements in one transaction" || !strings.HasPrefix(r.SQL, "BEGIN;") || !strings.HasSuffix(r.SQL, "COMMIT;") {
		t.Fatalf("%+v %v", r, err)
	}
	if err := s.Revert(users, 0, 3); err != nil {
		t.Fatal(err)
	}
	if p := s.Rows(ctx, users, everything); p.Unsaved != 1 || p.Rows[0].Cells[3].Edited || !p.Rows[1].Cells[3].Edited {
		t.Error("revert", p.Unsaved)
	}
	if err := s.Revert(users, -1, 3); err == nil {
		t.Error("a row that is not there")
	}
	if res := s.Commit(ctx, users); res.Done != 1 || res.Failed || res.Row != -1 {
		t.Errorf("%+v", res)
	}
}

func TestFilterForACell(t *testing.T) {
	s, _ := opened(t, "PostgreSQL", nil)
	rowsOf(t, s, events)
	for _, c := range []struct {
		id, col int
		want    string
	}{
		{5, 0, "id = 5"},           // a number is not quoted
		{5, 1, "note = 'it''s 5'"}, // a quote is doubled
		{1, 1, "note IS NULL"},     // NULL is not equal to anything
	} {
		if got, err := s.FilterFor(events, c.id, c.col); err != nil || got != c.want {
			t.Errorf("%q, want %q (%v)", got, c.want, err)
		}
	}
	if _, err := s.FilterFor(events, 5, 2); err == nil {
		t.Error("a binary value")
	}
	if _, err := s.FilterFor(events, 9999, 0); err == nil {
		t.Error("a row that is not loaded")
	}

	// Names that are not plain are quoted, in the dialect of the server.
	m, _ := opened(t, "MySQL", nil)
	rowsOf(t, m, events)
	m.fetched[key(events)].columns[1].Name = "Odd `name`"
	if got, _ := m.FilterFor(events, 5, 1); got != "`Odd ``name``` = 'it''s 5'" {
		t.Error(got)
	}

	sample := New()
	if got, err := sample.FilterFor(users, 0, 3); err != nil || got != "plan = 'team'" {
		t.Error(got, err)
	}
	if _, err := sample.FilterFor(users, 0, 99); err == nil {
		t.Error("no such column")
	}
	if err := sample.Edit(users, 0, 2, "", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := sample.FilterFor(users, 0, 2); got != "name IS NULL" {
		t.Error(got)
	}
}
