package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"rowlark/model"
)

const (
	maxCell  = 200  // runes of a cell ever sent to the grid; the editor asks for the rest
	maxBlock = 1000 // rows in one answer
	sampled  = 100  // rows measured to size the columns
)

// Ref names one object of one connection.
type Ref struct {
	Conn   string `json:"conn"`
	DB     string `json:"db"`
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

// Query says which rows of a table are wanted. There is no sort: the user
// sorts with ORDER BY in the SQL tab.
type Query struct {
	Where  string `json:"where"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

type Column struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Key      bool   `json:"key"`     // part of the primary key
	Numeric  bool   `json:"numeric"` // right-aligned
	Chars    int    `json:"chars"`   // the longest text seen, to size the column
}

type Cell struct {
	Text    string `json:"text"`
	Null    bool   `json:"null"`
	Edited  bool   `json:"edited"`
	Was     string `json:"was"` // what an edited cell held before
	WasNull bool   `json:"wasNull"`
}

type Row struct {
	ID    int    `json:"id"` // stays the same when filtered
	Cells []Cell `json:"cells"`
}

// Page is a block of rows.
type Page struct {
	Columns []Column `json:"columns"`
	Rows    []Row    `json:"rows"`
	Matched int      `json:"matched"` // rows passing the filter
	Total   int      `json:"total"`
	Unsaved int      `json:"unsaved"`
	Problem string   `json:"problem"` // why the filter was not applied, or nothing was read
	// Whether cells can be changed: tables, and on a server only those with a
	// primary key, which says why when it is missing.
	Editable bool   `json:"editable"`
	ReadOnly string `json:"readOnly"`
}

func key(r Ref) string { return r.Conn + "\x00" + r.DB + "\x00" + r.Schema + "\x00" + r.Name }

// held is a table in memory, with what is slow to work out about a large one.
type held struct {
	*model.Table
	view    *view
	unsaved int // -1 until counted again
}

// view is which rows pass one filter.
type view struct {
	where string
	ids   []int // positions in Rows; nil is every row as it is
	err   error
}

// order works the rows out once and keeps them for the blocks that follow.
// Staged edits do not move rows: they stay put until Commit or Discard.
func (h *held) order(q Query) *view {
	if v := h.view; v != nil && v.where == q.Where {
		return v
	}
	v := &view{where: q.Where}
	if strings.TrimSpace(q.Where) != "" {
		v.ids, v.err = h.View(q.Where)
	}
	h.view = v
	return v
}

func (h *held) Pending() int {
	if h.unsaved < 0 {
		h.unsaved = h.Table.Pending()
	}
	return h.unsaved
}

func (h *held) Set(r *model.Row, col int, v model.Value) {
	h.Table.Set(r, col, v)
	h.unsaved = -1
}

func (h *held) Discard() {
	h.Table.Discard()
	h.view, h.unsaved = nil, -1
}

func (h *held) Apply() {
	h.Table.Apply()
	h.view, h.unsaved = nil, -1
}

// table is the rows of an object. The lock must be held.
func (s *Service) table(r Ref) *held {
	k := key(r)
	if s.data[k] == nil {
		s.data[k] = &held{Table: model.SampleTable(r.Name), unsaved: -1}
	}
	return s.data[k]
}

// cut shortens a value for the grid: one cell can hold megabytes.
func cut(s string) string {
	n := 0
	for i := range s {
		if n == maxCell {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

func cellOf(r *model.Row, c int) Cell {
	v := r.Get(c)
	_, edited := r.Edits[c]
	cell := Cell{Text: v.Text, Null: v.Null, Edited: edited}
	if edited {
		cell.Was, cell.WasNull = r.Values[c].Text, r.Values[c].Null
	}
	return cell
}

// page turns the rows from offset into what the window draws. ids says which
// rows, in what order; nil is all of them.
func page(t *model.Table, ids []int, offset, limit, unsaved int) Page {
	matched := len(t.Rows)
	if ids != nil {
		matched = len(ids)
	}
	p := Page{Columns: []Column{}, Rows: []Row{}, Matched: matched, Total: len(t.Rows), Unsaved: unsaved}
	for i, c := range t.Columns {
		chars := utf8.RuneCountInString(c.Name)
		for _, r := range t.Rows[:min(len(t.Rows), sampled)] {
			chars = max(chars, utf8.RuneCountInString(cut(r.Get(i).String())))
		}
		p.Columns = append(p.Columns, Column{Name: c.Name, Type: c.Type, Nullable: c.Nullable, Numeric: c.Numeric(), Chars: chars})
	}
	offset = max(0, min(offset, matched))
	if limit <= 0 || limit > maxBlock {
		limit = maxBlock
	}
	for n := offset; n < min(matched, offset+limit); n++ {
		id := n
		if ids != nil {
			id = ids[n]
		}
		row := Row{ID: id, Cells: []Cell{}}
		for c := range t.Columns {
			cell := cellOf(t.Rows[id], c)
			cell.Text = cut(cell.Text)
			row.Cells = append(row.Cells, cell)
		}
		p.Rows = append(p.Rows, row)
	}
	return p
}

// A real table must never be shown made-up rows.
var errNotSample = errors.New("this is only for sample data")

func notYet() Page {
	p := noRows()
	p.Problem = "Reading structure and source from a server is not connected yet."
	return p
}

// Rows is a block of a table, filtered.
func (s *Service) Rows(ctx context.Context, r Ref, q Query) Page {
	if !s.sample() {
		return s.read(ctx, r, q)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.table(r)
	v := t.order(q)
	p := page(t.Table, v.ids, q.Offset, q.Limit, t.Pending())
	p.Editable = r.Kind == string(model.Tables)
	if p.Editable && len(p.Columns) > 0 {
		p.Columns[0].Key = true // the sample's first column is its key
	}
	if v.err != nil {
		p.Problem = v.err.Error()
	}
	return p
}

func (s *Service) cell(r Ref, id, col int) (*held, *model.Row, error) {
	if !s.sample() {
		return nil, nil, errNotSample
	}
	t := s.table(r)
	if id < 0 || id >= len(t.Rows) || col < 0 || col >= len(t.Columns) {
		return nil, nil, errors.New("there is no such cell")
	}
	return t, t.Rows[id], nil
}

// Value is one cell in full, for editing and copying.
func (s *Service) Value(r Ref, id, col int) (Cell, error) {
	if !s.sample() {
		return s.serverValue(r, id, col)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, row, err := s.cell(r, id, col)
	if err != nil {
		return Cell{}, err
	}
	return cellOf(row, col), nil
}

// Edit stages a new value for a cell. Only tables can be edited.
func (s *Service) Edit(r Ref, id, col int, text string, null bool) error {
	if !s.sample() {
		return s.serverEdit(r, id, col, text, null)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Kind != string(model.Tables) {
		return errors.New("only tables can be edited")
	}
	t, row, err := s.cell(r, id, col)
	if err != nil {
		return err
	}
	v := model.Text(text)
	if null {
		if !t.Columns[col].Nullable {
			return fmt.Errorf("column %q cannot be NULL", t.Columns[col].Name)
		}
		v = model.Null
	}
	t.Set(row, col, v)
	return nil
}

// Discard drops the staged edits of a table.
func (s *Service) Discard(r Ref) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sample() {
		delete(s.staged, key(r))
		return
	}
	s.table(r).Discard()
}

func (s *Service) dialect(conn string) model.Dialect {
	c, _ := s.find(conn) // a gone connection writes Postgres SQL, which is only text
	if c.Engine == "" {
		return model.Postgres
	}
	return c.Dialect()
}

// InsertSQL is a row written out as an INSERT, to copy.
func (s *Service) InsertSQL(r Ref, id int) (string, error) {
	if !s.sample() {
		return s.serverInsert(r, id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, row, err := s.cell(r, id, 0)
	if err != nil {
		return "", err
	}
	return t.Insert(row, s.dialect(r.Conn)), nil
}

// SelectSQL is the query the Query button writes.
func (s *Service) SelectSQL(r Ref) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return "SELECT * FROM " + model.Qualified(s.namespace(r), r.Name, s.dialect(r.Conn)) + " LIMIT 100;"
}

// IndexSQL is the start of a CREATE INDEX, for the user to finish and run.
func (s *Service) IndexSQL(r Ref) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dialect(r.Conn)
	return "CREATE INDEX " + model.Qualified("", r.Name+"_column_idx", d) +
		" ON " + model.Qualified(s.namespace(r), r.Name, d) + " (column_name);"
}

// namespace is what to write before a table's name. On MySQL it is the
// database, since the connection may be using another one.
func (s *Service) namespace(r Ref) string {
	if r.Schema == "" && !s.sample() {
		return r.DB
	}
	return r.Schema
}

// Parts are the sections of an object's Structure screen.
func (s *Service) Parts(kind string) []string { return model.Parts(model.Kind(kind)) }

// Structure is one of those sections.
func (s *Service) Structure(r Ref, part string) Page {
	if !s.sample() {
		return notYet()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := model.SampleStructure(s.table(r).Table, part)
	return page(t, nil, 0, 0, 0)
}

// Source is what a view-only object is: its definition, or a list of
// properties when it has none.
type Source struct {
	Text       string `json:"text"`
	Properties Page   `json:"properties"`
}

func (s *Service) Source(r Ref) Source {
	if !s.sample() {
		return Source{Properties: notYet()}
	}
	if text := model.SampleSource(model.Kind(r.Kind), r.Schema, r.Name); text != "" {
		return Source{Text: text, Properties: Page{Columns: []Column{}, Rows: []Row{}}}
	}
	t := model.SampleProperties(model.Kind(r.Kind))
	return Source{Properties: page(t, nil, 0, 0, 0)}
}

// Warning is why a statement deserves a Confirm | Cancel prompt, or "".
func (s *Service) Warning(sql string) string { return model.Destructive(sql) }

// Result is what running a query gave. The rows stay here: Page is the first
// block, and Results has the rest.
type Result struct {
	ID      int      `json:"id"`  // different for every run
	Ran     bool     `json:"ran"` // there are rows to show
	Failed  bool     `json:"failed"`
	Status  string   `json:"status"`
	Notices []string `json:"notices"`
	// "open" or "aborted" when the session is left inside a transaction.
	Transaction string `json:"transaction"`
	Page        Page   `json:"page"`
}

// resultKey is where the result of one SQL tab is kept.
func resultKey(conn string, tab int) string { return conn + "\x00" + strconv.Itoa(tab) }

func noRows() Page { return Page{Columns: []Column{}, Rows: []Row{}} }

// Run sends sql, exactly as given, to a database. On the sample data it answers
// the one query that understands.
func (s *Service) Run(ctx context.Context, conn, db string, tab int, sql string) Result {
	if !s.sample() {
		return s.run(ctx, conn, db, tab, sql)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs++
	delete(s.results, resultKey(conn, tab))
	name, limit, ok := model.ParseSample(sql)
	if !ok {
		return Result{ID: s.runs, Status: "Not run: there is no database yet. Sample data answers: SELECT * FROM table [LIMIT n]", Notices: []string{}, Page: noRows()}
	}
	src := s.table(Ref{Conn: conn, DB: db, Schema: s.schemaOf(conn, db, name), Name: name})
	n := len(src.Rows)
	if limit >= 0 {
		n = min(n, limit)
	}
	// A query returns what is saved, not staged edits. The values are shared:
	// Commit copies a row before changing it.
	result := &model.Table{Name: name, Columns: src.Columns, Rows: make([]*model.Row, n)}
	for i, r := range src.Rows[:n] {
		result.Rows[i] = &model.Row{Values: r.Values}
	}
	s.results[resultKey(conn, tab)] = result
	return Result{ID: s.runs, Ran: true, Status: fmt.Sprintf("%d rows (sample data)", n), Notices: []string{}, Page: page(result, nil, 0, 0, 0)}
}

// Results is a block of the rows a SQL tab's last run gave.
func (s *Service) Results(conn string, tab, offset, limit int) Page {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sample() {
		return s.output[resultKey(conn, tab)].page(offset, limit)
	}
	t := s.results[resultKey(conn, tab)]
	if t == nil {
		return noRows()
	}
	return page(t, nil, offset, limit, 0)
}

// ResultValue is one cell of a result in full, for copying.
func (s *Service) ResultValue(conn string, tab, row, col int) (Cell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sample() {
		return s.output[resultKey(conn, tab)].value(row, col)
	}
	t := s.results[resultKey(conn, tab)]
	if t == nil || row < 0 || row >= len(t.Rows) || col < 0 || col >= len(t.Columns) {
		return Cell{}, errors.New("there is no such cell")
	}
	return cellOf(t.Rows[row], col), nil
}

// CloseResult lets go of a closed tab's rows, stopping its query.
func (s *Service) CloseResult(conn string, tab int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := resultKey(conn, tab)
	if r := s.running[k]; r != nil {
		r.cancel()
		delete(s.running, k)
	}
	delete(s.results, k)
	delete(s.output, k)
}

// schemaOf finds the first schema holding an object of that name, so that a
// query reads the same sample rows as the object's own tab.
func (s *Service) schemaOf(conn, db, name string) string {
	c, _ := s.find(conn)
	for _, d := range c.Databases {
		for _, sc := range d.Schemas {
			for _, f := range sc.Folders {
				if d.Name == db && slices.ContainsFunc(f.Objects, func(o model.Object) bool { return o.Name == name }) {
					return sc.Name
				}
			}
		}
	}
	return ""
}
