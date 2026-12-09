package db

import (
	"errors"
	"regexp"
	"testing"
)

func TestMySQLWarnings(t *testing.T) {
	needServers(t)
	numbered := regexp.MustCompile(` \(\d+\)$`)
	for _, port := range myPorts {
		m := mysqlAt(t, port)
		run(t, m, "DROP TABLE IF EXISTS w_t; CREATE TABLE w_t (n int)")

		// A statement that works, with a warning: the count is not lost to it.
		r, s, err := tryRun(m, "INSERT IGNORE INTO w_t VALUES ('abc'), (2)")
		if err != nil || s.Affected != 2 || len(r.notices) == 0 || r.notices[0].Severity != "WARNING" || !numbered.MatchString(r.notices[0].Message) {
			t.Error(port, "insert", s, r.notices, err)
		}
		// Rows and a warning together.
		r, s, err = tryRun(m, "SELECT CAST('abc' AS SIGNED)")
		if err != nil || s.Returned != 1 || len(r.notices) != 1 || r.notices[0].Message != "Truncated incorrect INTEGER value: 'abc' (1292)" {
			t.Error(port, "select", s, r.notices, err)
		}
		// A note is not a warning.
		r, _, err = tryRun(m, "DROP TABLE IF EXISTS w_no_such_table")
		if err != nil || len(r.notices) != 1 || r.notices[0].Severity != "NOTE" {
			t.Error(port, "note", r.notices, err)
		}
		// Nothing to say is nothing.
		r, s, err = tryRun(m, "UPDATE w_t SET n = n")
		if err != nil || len(r.notices) != 0 || s.Affected != 0 {
			t.Error(port, "quiet", s, r.notices, err)
		}
		if _, s, _ = tryRun(m, "DELETE FROM w_t"); s.Affected != 2 {
			t.Error(port, "affected", s)
		}
		// A reader that gives up on the notices stops the run.
		stop := errors.New("enough")
		if _, err := m.Run(ctx, "SELECT CAST('abc' AS SIGNED)", func(e Event) error {
			if e.Notice != nil {
				return stop
			}
			return nil
		}); err != stop {
			t.Error(port, "stopped", err)
		}
		// The session still works after that.
		if r := run(t, m, "SELECT 1"); len(r.rows) != 1 {
			t.Error(port, "still works")
		}
		run(t, m, "DROP TABLE w_t")
	}
}
