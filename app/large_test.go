package app

import (
	"context"
	"strings"
	"testing"
)

var archive = Ref{Conn: "local-postgres", DB: "rowlark_test", Schema: "public",
	Name: "customer_subscription_billing_adjustment_audit_log_archive_2026", Kind: "Tables"}

func TestMillionRows(t *testing.T) {
	s := New()
	p := s.Rows(context.Background(), archive, Query{Offset: 1_199_900, Limit: 200})
	if last := p.Rows[len(p.Rows)-1].Cells[0].Text; strings.HasPrefix(last, "-") {
		t.Fatal("a negative id", last)
	}
	if p.Total != 1_200_000 || len(p.Rows) != 100 || p.Rows[99].ID != 1_199_999 {
		t.Fatal(p.Total, len(p.Rows))
	}

	// The order is worked out once, however many blocks are read from it.
	pro := Query{Where: "plan = 'pro'", Limit: 200}
	s.Rows(context.Background(), archive, pro)
	first := s.data[key(archive)].view
	pro.Offset = 100_000
	s.Rows(context.Background(), archive, pro)
	if s.data[key(archive)].view != first {
		t.Fatal("filtered again for the next block")
	}
	pro.Where = "plan = 'free'"
	s.Rows(context.Background(), archive, pro)
	if s.data[key(archive)].view == first {
		t.Fatal("kept the rows of another filter")
	}
}

func TestRowsStayPutUntilCommitted(t *testing.T) {
	s := New()
	pro := Query{Where: "plan = 'pro'", Limit: 200}
	all := s.Rows(context.Background(), users, pro)
	before := all.Rows[0]
	if err := s.Edit(users, before.ID, 3, "zzz", false); err != nil {
		t.Fatal(err)
	}
	p := s.Rows(context.Background(), users, pro)
	if p.Matched != all.Matched || p.Rows[0].ID != before.ID || p.Rows[0].Cells[3].Text != "zzz" || p.Unsaved != 1 {
		t.Fatal("the row left the filter while being edited", p.Rows[0])
	}
	s.Commit(context.Background(), users)
	p = s.Rows(context.Background(), users, pro)
	if p.Matched != all.Matched-1 || p.Rows[0].ID == before.ID || p.Unsaved != 0 {
		t.Fatal("still shown after commit", p.Matched)
	}
	next := p.Rows[0]
	if err := s.Edit(users, next.ID, 3, "aaa", false); err != nil {
		t.Fatal(err)
	}
	s.Discard(users)
	if p = s.Rows(context.Background(), users, pro); p.Unsaved != 0 || p.Rows[0].Cells[3].Text != next.Cells[3].Text {
		t.Fatal("discard", p.Unsaved)
	}
}

func TestResultsArePaged(t *testing.T) {
	s := New()
	r := s.Run(context.Background(), "local-postgres", "rowlark_test", 7, "select * from "+archive.Name)
	if r.Page.Matched != 1_200_000 || r.Status != "1200000 rows (sample data)" || len(r.Page.Rows) != maxBlock {
		t.Fatal(r.Page.Matched, r.Status, len(r.Page.Rows))
	}
	p := s.Results("local-postgres", 7, 1_199_900, 200)
	if p.Matched != 1_200_000 || len(p.Rows) != 100 || p.Rows[99].ID != 1_199_999 {
		t.Fatal(p.Matched, len(p.Rows))
	}
	if next := s.Run(context.Background(), "local-postgres", "rowlark_test", 7, "select * from users"); next.ID == r.ID {
		t.Fatal("two runs look the same to the window")
	}
}

func TestResultsKeepWhatWasRead(t *testing.T) {
	s := New()
	long := strings.Repeat("x", 1000)
	if err := s.Edit(users, 0, 1, long, false); err != nil {
		t.Fatal(err)
	}
	s.Commit(context.Background(), users)
	s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "select * from users")
	if err := s.Edit(users, 0, 1, "changed", false); err != nil {
		t.Fatal(err)
	}
	s.Commit(context.Background(), users)
	// The whole value, not the start the grid shows, and as it was when run.
	if v, err := s.ResultValue("local-postgres", 1, 0, 1); err != nil || v.Text != long {
		t.Fatal(len(v.Text), err)
	}
	for _, at := range [][2]int{{-1, 0}, {200, 0}, {0, -1}, {0, 7}} {
		if _, err := s.ResultValue("local-postgres", 1, at[0], at[1]); err == nil {
			t.Fatal("read", at)
		}
	}
}

func TestResultsAreLetGo(t *testing.T) {
	s := New()
	run := func() { s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "select * from users") }
	held := func(conn string) int { return s.Results(conn, 1, 0, 10).Matched }
	gone := func(why string) {
		t.Helper()
		if held("local-postgres") != 0 {
			t.Fatal("still held after", why)
		}
		if _, err := s.ResultValue("local-postgres", 1, 0, 0); err == nil {
			t.Fatal("still readable after", why)
		}
	}
	run()
	s.CloseResult("local-postgres", 1)
	gone("closing the tab")
	run()
	s.Disconnect("local-postgres")
	gone("disconnecting")
	run()
	s.Run(context.Background(), "local-postgres", "rowlark_test", 1, "drop table users")
	gone("a run with no result")

	run()
	f, err := s.Form("local-postgres")
	if err != nil {
		t.Fatal(err)
	}
	f.Name = "renamed"
	if _, err := s.Save("local-postgres", f); err != nil {
		t.Fatal(err)
	}
	if held("renamed") != 200 {
		t.Fatal("lost by renaming")
	}
	s.Delete("renamed")
	if held("renamed") != 0 {
		t.Fatal("still held after deleting")
	}
}
