package app

// Editing the rows of a table on a server. Edits are kept by the row's primary
// key as it was read, not by position: blocks come and go while scrolling, and
// a filter puts other rows at the same positions. Nothing reaches the server
// until Commit, which sends all of them in one transaction.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rowlark/db"
	"rowlark/model"
)

// stagedRow is the edits to one row.
type stagedRow struct {
	key  []db.CellText       // the row's key as it was read
	sets []db.CellText       // in the order first edited
	was  map[string]db.Value // each edited column as it was read
}

// staged is the edits to one table.
type staged struct {
	rows  map[string]*stagedRow
	order []string // rows in the order first edited, so a commit is repeatable
}

// rowKey names a row by its key's text. Quoting keeps one key from looking
// like another.
func rowKey(key []db.CellText) string {
	var b strings.Builder
	for _, c := range key {
		b.WriteString(strconv.Quote(c.Text))
		b.WriteByte(',')
	}
	return b.String()
}

func (st *staged) count() int {
	if st == nil {
		return 0
	}
	n := 0
	for _, r := range st.rows {
		n += len(r.sets)
	}
	return n
}

// set stages a value. Setting a cell back to what was read removes the edit.
func (st *staged) set(key []db.CellText, was db.Value, c db.CellText) {
	k := rowKey(key)
	row := st.rows[k]
	if was.Kind == db.Null && c.Null || was.Kind != db.Null && !c.Null && was.Text == c.Text {
		st.revert(k, c.Column)
		return
	}
	if row == nil {
		row = &stagedRow{key: key, was: map[string]db.Value{}}
		st.rows[k] = row
		st.order = append(st.order, k)
	}
	row.was[c.Column] = was
	if i := slices.IndexFunc(row.sets, func(x db.CellText) bool { return x.Column == c.Column }); i >= 0 {
		row.sets[i] = c
		return
	}
	row.sets = append(row.sets, c)
}

func (st *staged) revert(k, column string) {
	row := st.rows[k]
	if row == nil {
		return
	}
	row.sets = slices.DeleteFunc(row.sets, func(x db.CellText) bool { return x.Column == column })
	delete(row.was, column)
	if len(row.sets) == 0 {
		delete(st.rows, k)
		st.order = slices.DeleteFunc(st.order, func(x string) bool { return x == k })
	}
}

// edits is what Commit sends.
func (st *staged) edits() []db.RowEdit {
	out := make([]db.RowEdit, 0, len(st.order))
	for _, k := range st.order {
		out = append(out, db.RowEdit{Key: st.rows[k].key, Set: st.rows[k].sets})
	}
	return out
}

// keyCells is a row's key as it was read.
func (f *fetched) keyCells(values []db.Value) []db.CellText {
	out := make([]db.CellText, len(f.keyAt))
	for i, at := range f.keyAt {
		out[i] = db.CellText{Column: f.columns[at].Name, Text: values[at].Text}
	}
	return out
}

func (f *fetched) column(name string) int {
	return slices.IndexFunc(f.columns, func(c db.Column) bool { return c.Name == name })
}

// keyPositions finds the key's columns among the read ones; none if one is
// missing.
func keyPositions(columns []db.Column, key []string) []int {
	var at []int
	for _, name := range key {
		i := slices.IndexFunc(columns, func(c db.Column) bool { return c.Name == name })
		if i < 0 {
			return nil
		}
		at = append(at, i)
	}
	return at
}

// overlay puts the staged edits on rows just read. The lock must be held.
func (s *Service) overlay(r Ref, f *fetched, values [][]db.Value, rows []Row) {
	st := s.staged[key(r)]
	if st == nil || len(f.keyAt) == 0 {
		return
	}
	dialect := s.dialect(r.Conn)
	for i, v := range values {
		sr := st.rows[rowKey(f.keyCells(v))]
		if sr == nil {
			continue
		}
		for _, c := range sr.sets {
			col := f.column(c.Column)
			if col < 0 {
				continue
			}
			cell := &rows[i].Cells[col]
			cell.Edited, cell.Null, cell.Text = true, c.Null, cut(c.Text)
			if c.Null {
				cell.Text = ""
			}
			was := sr.was[c.Column]
			cell.WasNull, cell.Was = was.Kind == db.Null, cut(shown(was, dialect, maxCell))
		}
	}
}

// serverEdit stages a value for a cell of a row that was read.
func (s *Service) serverEdit(r Ref, id, col int, text string, null bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, values, err := s.row(r, id)
	if err != nil {
		return err
	}
	if r.Kind != string(model.Tables) {
		return errors.New("only tables can be edited")
	}
	if len(f.keyAt) == 0 {
		return errNoKey
	}
	if col < 0 || col >= len(values) {
		return errors.New("there is no such cell")
	}
	for _, at := range append([]int{col}, f.keyAt...) {
		if values[at].Kind == db.Bytes {
			return errors.New("binary values cannot be edited yet")
		}
	}
	st := s.staged[key(r)]
	if st == nil {
		st = &staged{rows: map[string]*stagedRow{}}
		s.staged[key(r)] = st
	}
	st.set(f.keyCells(values), values[col], db.CellText{Column: f.columns[col].Name, Text: text, Null: null})
	if st.count() == 0 {
		delete(s.staged, key(r))
	}
	return nil
}

var errNoKey = errors.New("this table has no primary key, so its rows cannot be told apart")

// serverRevert takes back the edit of one cell.
func (s *Service) serverRevert(r Ref, id, col int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, values, err := s.row(r, id)
	if err != nil || col < 0 || col >= len(values) {
		return errors.New("that row is no longer loaded")
	}
	if st := s.staged[key(r)]; st != nil && len(f.keyAt) > 0 {
		st.revert(rowKey(f.keyCells(values)), f.columns[col].Name)
		if st.count() == 0 {
			delete(s.staged, key(r))
		}
	}
	return nil
}

// CommitResult is how a Commit went. A refusal is an answer, not an error: the
// edits are all still staged, and the server's own words are in Message.
type CommitResult struct {
	Done    int    `json:"done"` // cells saved
	Failed  bool   `json:"failed"`
	Message string `json:"message"`
	Row     int    `json:"row"` // the row the server refused, as its id; -1 when unknown
	Col     int    `json:"col"` // and the column; -1 when unknown
}

// Commit saves the staged edits of a table. On a server they go in one
// transaction, so either all of them are saved or none.
func (s *Service) Commit(ctx context.Context, r Ref) CommitResult {
	if s.sample() {
		s.mu.Lock()
		defer s.mu.Unlock()
		t := s.table(r)
		n := t.Pending()
		t.Apply()
		return CommitResult{Done: n, Row: -1, Col: -1}
	}
	s.mu.Lock()
	st := s.staged[key(r)]
	d := s.live[r.Conn]
	var query db.EditQuery
	n := st.count()
	if n > 0 {
		query = db.EditQuery{Database: r.DB, Schema: r.Schema, Table: r.Name, Rows: st.edits()}
	}
	s.mu.Unlock()
	if n == 0 {
		return CommitResult{Row: -1, Col: -1}
	}
	if d == nil {
		return CommitResult{Failed: true, Message: errNotConnected.Error(), Row: -1, Col: -1}
	}
	if err := d.ApplyEdits(ctx, query); err != nil {
		return s.refused(r, query, err)
	}
	s.mu.Lock()
	delete(s.staged, key(r))
	s.mu.Unlock()
	return CommitResult{Done: n, Row: -1, Col: -1}
}

// refused says which cell the server refused, when it can be found.
func (s *Service) refused(r Ref, q db.EditQuery, err error) CommitResult {
	res := CommitResult{Failed: true, Message: err.Error(), Row: -1, Col: -1}
	var applied *db.ApplyError
	if !errors.As(err, &applied) || applied.Row < 0 || applied.Row >= len(q.Rows) {
		return res
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fetched[key(r)]
	if f == nil {
		return res
	}
	bad := q.Rows[applied.Row]
	// The row's id is its place in what is loaded, if it is loaded.
	for at, rows := range f.blocks {
		for i, values := range rows {
			if rowKey(f.keyCells(values)) == rowKey(bad.Key) {
				res.Row = at + i
			}
		}
	}
	res.Col = f.column(applied.Column)
	// Some servers do not say which column. A row with one edit leaves no doubt.
	if res.Col < 0 && len(bad.Set) == 1 {
		res.Col = f.column(bad.Set[0].Column)
	}
	return res
}

// Review is SQL for the user to read.
type Review struct {
	Title string `json:"title"`
	SQL   string `json:"sql"`
	Note  string `json:"note"`
}

// Review shows what Commit would send, or when nothing is staged, what reads
// the rows now. It is the same text the drivers build the statements from, with
// the values written in.
func (s *Service) Review(ctx context.Context, r Ref, where string) (Review, error) {
	if s.sample() {
		return s.sampleReview(r, where)
	}
	s.mu.Lock()
	st := s.staged[key(r)]
	d := s.live[r.Conn]
	var edits []db.RowEdit
	if st.count() > 0 {
		edits = st.edits()
	}
	s.mu.Unlock()
	if d == nil {
		return Review{}, errNotConnected
	}
	if len(edits) > 0 {
		sql, err := d.EditSQL(ctx, db.EditQuery{Database: r.DB, Schema: r.Schema, Table: r.Name, Rows: edits})
		if err != nil {
			return Review{}, err
		}
		return Review{
			Title: fmt.Sprintf("Commit will send %s in one transaction", plural(len(edits), "statement")),
			SQL:   strings.Join(sql, "\n\n"),
			Note:  "Shown with the values filled in. Each row is found by its original key. If any statement fails, everything is rolled back.",
		}, nil
	}
	q := tableQuery(r, where)
	q.Limit = maxBlock
	sql, err := d.ReadSQL(ctx, q)
	if err != nil {
		return Review{}, err
	}
	return Review{Title: "SQL that reads these rows", SQL: sql, Note: "Rows are read in blocks as you scroll, so the LIMIT and OFFSET change."}, nil
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// sampleReview is the same for the made-up tables.
func (s *Service) sampleReview(r Ref, where string) (Review, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.table(r)
	d := s.dialect(r.Conn)
	if t.Pending() > 0 {
		sql := t.Statements(d)
		return Review{Title: fmt.Sprintf("Commit will send %s in one transaction", plural(len(sql), "statement")),
			SQL: "BEGIN;\n\n" + strings.Join(sql, "\n\n") + "\n\nCOMMIT;", Note: "Sample data: nothing is sent to a database."}, nil
	}
	sql := "SELECT * FROM " + s.namespace(r) + "." + r.Name
	if strings.TrimSpace(where) != "" {
		sql += " WHERE " + where
	}
	return Review{Title: "SQL that reads these rows", SQL: sql + ";", Note: "Sample data: nothing is sent to a database."}, nil
}

// Revert takes back the edit of one cell, leaving the others.
func (s *Service) Revert(r Ref, id, col int) error {
	if !s.sample() {
		return s.serverRevert(r, id, col)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, row, err := s.cell(r, id, col)
	if err != nil {
		return err
	}
	t.Set(row, col, row.Values[col]) // the original removes the edit
	return nil
}

var (
	plainName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	number    = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
)

// FilterFor is a condition for the filter bar that finds the rows holding the
// same value as a cell. A number is not quoted, because MySQL would compare a
// quoted one as a float.
func (s *Service) FilterFor(r Ref, id, col int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var name, text string
	var null, numeric bool
	if s.sample() {
		t, row, err := s.cell(r, id, col)
		if err != nil {
			return "", err
		}
		v := row.Get(col)
		name, text, null, numeric = t.Columns[col].Name, v.Text, v.Null, t.Columns[col].Numeric()
	} else {
		f, values, err := s.row(r, id)
		if err != nil || col < 0 || col >= len(values) {
			return "", errors.New("that row is no longer loaded")
		}
		v := values[col]
		if v.Kind == db.Bytes {
			return "", errors.New("a binary value cannot be used in a filter yet")
		}
		name, text, null, numeric = f.columns[col].Name, v.Text, v.Kind == db.Null, f.columns[col].Numeric
	}
	dialect := s.dialect(r.Conn)
	quote := `"`
	if dialect == model.MySQL {
		quote = "`"
	}
	ident := name
	if !plainName.MatchString(name) {
		ident = quote + strings.ReplaceAll(name, quote, quote+quote) + quote
	}
	switch {
	case null:
		return ident + " IS NULL", nil
	case numeric && number.MatchString(text):
		return ident + " = " + text, nil
	}
	text = strings.ReplaceAll(text, "'", "''")
	if dialect == model.MySQL {
		text = strings.ReplaceAll(text, `\`, `\\`)
	}
	return ident + " = '" + text + "'", nil
}
