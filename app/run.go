package app

// Running the user's SQL on a server. The statement goes as typed. Its rows are
// kept here and the window reads them in blocks.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"rowlark/db"
	"rowlark/model"
)

// How much of one result is held. Variables, so that tests can reach the ends.
var keptRows, keptBytes = 100_000, 100 << 20

const (
	keptNotices = 100
	cellCost    = 48 // roughly what a value takes besides its text
)

// output is what a SQL tab's last query returned.
type output struct {
	columns []db.Column
	chars   []int
	rows    [][]db.Value
	dialect model.Dialect
}

func (o *output) page(offset, limit int) Page {
	p := noRows()
	if o == nil {
		return p
	}
	if limit <= 0 || limit > maxBlock {
		limit = maxBlock
	}
	from := min(max(0, offset), len(o.rows))
	p.Rows = cellRows(o.rows[from:min(from+limit, len(o.rows))], from, o.dialect)
	for i, c := range o.columns {
		p.Columns = append(p.Columns, Column{Name: c.Name, Type: c.Type, Chars: o.chars[i]})
	}
	p.Matched, p.Total = len(o.rows), len(o.rows)
	return p
}

func (o *output) value(row, col int) (Cell, error) {
	if o == nil || row < 0 || row >= len(o.rows) || col < 0 || col >= len(o.columns) {
		return Cell{}, errors.New("there is no such cell")
	}
	if v := o.rows[row][col]; v.Kind != db.Null {
		return Cell{Text: shown(v, o.dialect, 0)}, nil
	}
	return Cell{Null: true}, nil
}

// running is a query that has not finished.
type running struct {
	database string
	cancel   context.CancelFunc
}

// Stop cancels the query of a SQL tab on the server. What it had returned stays.
func (s *Service) Stop(conn string, tab int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.running[resultKey(conn, tab)]; r != nil {
		r.cancel()
	}
}

// stopRuns cancels and forgets the queries of a connection. The lock must be
// held.
func (s *Service) stopRuns(conn string) {
	for k, r := range s.running {
		if strings.HasPrefix(k, conn+"\x00") {
			r.cancel()
			delete(s.running, k)
		}
	}
}

// collector gathers the events of a query. Of several result sets the last one
// is kept. A huge result is still read to its end, because stopping it early
// would undo a statement that changes data as it returns rows.
type collector struct {
	out     *output
	sets    int
	size    int
	count   int // rows of the current result set, kept or not
	notices []string
}

func (c *collector) emit(e db.Event) error {
	switch {
	case e.Columns != nil:
		c.sets++
		c.out = &output{columns: e.Columns, dialect: c.out.dialect}
		c.size, c.count = 0, 0
	case e.Notice != nil:
		if len(c.notices) < keptNotices {
			c.notices = append(c.notices, cut(e.Notice.Severity+": "+e.Notice.Message))
		}
	default:
		for _, row := range e.Rows {
			c.count++
			if len(c.out.rows) >= keptRows || c.size >= keptBytes {
				continue
			}
			for _, v := range row {
				c.size += len(v.Text) + cellCost
			}
			c.out.rows = append(c.out.rows, row)
		}
	}
	return nil
}

func took(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func rowCount(n int64) string {
	if n == 1 {
		return "1 row"
	}
	return fmt.Sprintf("%d rows", n)
}

// status is the one line saying how a query went.
func (c *collector) status(summary db.Summary, err error, elapsed time.Duration) string {
	if errors.Is(err, db.ErrCancelled) {
		s := "Cancelled after " + took(elapsed)
		if c.count > 0 {
			s += " · " + rowCount(int64(c.count)) + " read"
		}
		return s
	}
	if c.sets == 0 {
		s := "Done"
		if summary.Affected > 0 {
			s += " · " + rowCount(summary.Affected) + " changed"
		}
		return s + " · " + took(elapsed)
	}
	s := rowCount(int64(c.count))
	if kept := len(c.out.rows); kept < c.count {
		s = fmt.Sprintf("First %d of %s", kept, s)
	}
	s += " · " + took(elapsed)
	if c.sets > 1 {
		s += fmt.Sprintf(" · last of %d results", c.sets)
	}
	return s
}

func (s *Service) run(ctx context.Context, conn, database string, tab int, sql string) Result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	k := resultKey(conn, tab)

	s.mu.Lock()
	s.runs++
	r := Result{ID: s.runs, Notices: []string{}, Page: noRows()}
	delete(s.output, k)
	d := s.live[conn]
	dialect := s.dialect(conn)
	var refused string
	if d == nil {
		refused = errNotConnected.Error()
	}
	// One query at a time in each database's session. A second one would wait
	// unseen for the first.
	for other, q := range s.running {
		if strings.HasPrefix(other, conn+"\x00") && q.database == database {
			refused = "Another query is still running in " + database + ". Wait for it, or cancel it."
		}
	}
	if refused != "" {
		s.mu.Unlock()
		r.Failed, r.Status = true, refused
		return r
	}
	mine := &running{database: database, cancel: cancel}
	s.running[k] = mine
	s.mu.Unlock()

	c := &collector{out: &output{dialect: dialect}}
	var summary db.Summary
	start := time.Now()
	session, err := d.In(ctx, database)
	if err == nil {
		summary, err = session.Run(ctx, sql, c.emit)
	}
	elapsed := time.Since(start)
	if session != nil && err != nil && ctx.Err() != nil {
		err = db.ErrCancelled
	}
	// Asked even after a failure: that is when a transaction is left behind.
	if session != nil {
		after, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if state, stateErr := session.TransactionState(after); stateErr == nil {
			switch state {
			case db.TxOpen:
				r.Transaction = "open"
			case db.TxAborted:
				r.Transaction = "aborted"
			}
		}
	}

	r.Notices = append(r.Notices, c.notices...)
	if err != nil && !errors.Is(err, db.ErrCancelled) {
		r.Failed, r.Status = true, err.Error()
	} else {
		r.Status = c.status(summary, err, elapsed)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// The tab or the connection may have been closed meanwhile.
	if s.running[k] != mine {
		return r
	}
	delete(s.running, k)
	// Cancelled with nothing read is not a result without rows.
	empty := errors.Is(err, db.ErrCancelled) && c.count == 0
	if !r.Failed && !empty && c.sets > 0 {
		o := c.out
		o.chars = widths(o.columns, cellRows(o.rows[:min(len(o.rows), sampled)], 0, dialect))
		for i, column := range o.columns {
			o.chars[i] = max(o.chars[i], utf8.RuneCountInString(column.Name))
		}
		s.output[k] = o
		r.Ran, r.Page = true, o.page(0, maxBlock)
	}
	return r
}
