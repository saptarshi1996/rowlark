package db

import (
	"errors"
	"testing"
	"time"
)

// A query tab runs in its own database, in a session that lasts: what one run
// sets up, the next one sees.
func sessions(t *testing.T, d Driver, here, there, current, set, check string) {
	t.Helper()
	in := func(database string) Session {
		t.Helper()
		s, err := d.In(ctx, database)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	text := func(s Session, sql string) string {
		t.Helper()
		var got string
		if _, err := s.Run(ctx, sql, func(e Event) error {
			if len(e.Rows) > 0 {
				got = e.Rows[0][0].Text
			}
			return nil
		}); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return got
	}
	if in("") != in(here) {
		t.Error("the connected database has two sessions")
	}
	other := in(there)
	if got := text(other, current); got != there {
		t.Error("ran in", got)
	}
	if got := text(in(here), current); got != here {
		t.Error("moved the first session to", got)
	}
	text(other, set)
	if got := text(in(there), check); got != "7" {
		t.Error("the session forgot", got)
	}
	text(in(there), "BEGIN")
	if state, err := other.TransactionState(ctx); err != nil || state != TxOpen {
		t.Error("state", state, err)
	}
	if state, _ := d.TransactionState(ctx); state != TxIdle {
		t.Error("the first session has a transaction too", state)
	}
	text(in(there), "ROLLBACK")
	if _, err := d.In(ctx, "no_such_database"); err == nil {
		t.Error("opened a database that is not there")
	}
}

// Closing a connection stops what is running on it, instead of waiting.
func closeStopsRuns(t *testing.T, d Driver, database, sleep string) {
	t.Helper()
	s, err := d.In(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	for _, running := range []Session{d, s} {
		go func() {
			_, err := running.Run(ctx, sleep, func(Event) error { return nil })
			done <- err
		}()
	}
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	d.Close()
	for range 2 {
		// MySQL's SLEEP() reports an interruption by returning 1.
		if err := <-done; err != nil && !errors.Is(err, ErrCancelled) {
			t.Log(err)
		}
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Error("close waited", took)
	}
	if _, err := d.In(ctx, database); err == nil {
		t.Error("a new session after close")
	}
}

func TestSessions(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		sessions(t, postgres(t, port), "rowlark_test", "postgres", "SELECT current_database()", "CREATE TEMP TABLE kept AS SELECT 7", "SELECT * FROM kept")
		closeStopsRuns(t, postgres(t, port), "postgres", "SELECT pg_sleep(20)")
	}
	for _, port := range myPorts {
		sessions(t, mysqlAt(t, port), "rowlark_test", "information_schema", "SELECT DATABASE()", "SET @kept = 7", "SELECT @kept")
		closeStopsRuns(t, mysqlAt(t, port), "information_schema", "SELECT SLEEP(20)")
	}
}
