package app

// Rows of tables on a server. The database filters and counts; this
// keeps the blocks near what is on screen, for copying whole values.

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"unicode/utf8"

	"rowlark/db"
	"rowlark/model"
)

const keptBlocks = 8 // more than the window holds, so it never asks in vain

// fetched is what was lately read of one table.
type fetched struct {
	asked   string // the filter the blocks belong to
	keyAt   []int  // where the primary key's columns are; none for a table without one
	columns []db.Column
	chars   []int // column widths, set once so that scrolling does not move them
	blocks  map[int][][]db.Value
}

var errNotConnected = errors.New("Not connected. Reconnect from the connection menu.")

func tableQuery(r Ref, where string) db.TableQuery {
	return db.TableQuery{Database: r.DB, Schema: r.Schema, Table: r.Name, Where: where}
}

// shown is a value as text. Bytes are written in hex; limit, when not zero, is
// how many characters are wanted, so that a large one is not encoded in full.
func shown(v db.Value, dialect model.Dialect, limit int) string {
	if v.Kind != db.Bytes {
		return v.Text
	}
	prefix := `\x`
	if dialect == model.MySQL {
		prefix = "0x"
	}
	raw := v.Text
	if limit > 0 && len(raw) > limit {
		raw = raw[:limit]
	}
	return prefix + hex.EncodeToString([]byte(raw))
}

// read fetches a block from the server. Failures come back as the page's
// problem, in the server's own words.
func (s *Service) read(ctx context.Context, r Ref, q Query) Page {
	failed := func(err error) Page {
		p := noRows()
		p.Problem = err.Error()
		return p
	}
	if q.Limit <= 0 || q.Limit > maxBlock {
		q.Limit = maxBlock
	}
	q.Offset = max(0, q.Offset)
	asked := q.Where
	query := tableQuery(r, q.Where)
	query.Offset, query.Limit = q.Offset, q.Limit

	s.mu.Lock()
	d := s.live[r.Conn]
	dialect := s.dialect(r.Conn)
	s.mu.Unlock()
	if d == nil {
		return failed(errNotConnected)
	}
	block, err := d.ReadRows(ctx, query)
	if err != nil {
		return failed(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fetched[key(r)]
	if f == nil || !slices.Equal(f.columns, block.Columns) {
		f = &fetched{columns: block.Columns, blocks: map[int][][]db.Value{}}
		s.fetched[key(r)] = f
	}
	if f.asked != asked {
		f.asked, f.blocks = asked, map[int][][]db.Value{}
	}
	f.blocks[q.Offset] = block.Rows
	for len(f.blocks) > keptBlocks {
		furthest := q.Offset
		for at := range f.blocks {
			if abs(at-q.Offset) > abs(furthest-q.Offset) {
				furthest = at
			}
		}
		delete(f.blocks, furthest)
	}

	f.keyAt = keyPositions(block.Columns, block.Key)
	p := Page{Columns: []Column{}, Rows: cellRows(block.Rows, q.Offset, dialect), Matched: -1, Total: -1}
	s.overlay(r, f, block.Rows, p.Rows)
	p.Unsaved = s.staged[key(r)].count()
	// Only a table with a primary key can have its rows told apart.
	if r.Kind == string(model.Tables) {
		p.Editable = len(f.keyAt) > 0
		if !p.Editable {
			p.ReadOnly = "this table has no primary key"
		}
	}
	if len(block.Rows) < q.Limit {
		p.Matched = q.Offset + len(block.Rows) // the table ends here
	}
	if f.chars == nil && len(p.Rows) > 0 {
		f.chars = widths(block.Columns, p.Rows)
	}
	for i, c := range block.Columns {
		// A server's NOT NULL is its own to enforce, so nothing is held back here.
		column := Column{Name: c.Name, Type: c.Type, Numeric: c.Numeric, Nullable: true, Key: slices.Contains(f.keyAt, i), Chars: utf8.RuneCountInString(c.Name)}
		if f.chars != nil {
			column.Chars = f.chars[i]
		}
		p.Columns = append(p.Columns, column)
	}
	return p
}

// cellRows is values as the grid shows them, numbered from offset.
func cellRows(values [][]db.Value, offset int, dialect model.Dialect) []Row {
	rows := []Row{}
	for i, cells := range values {
		row := Row{ID: offset + i, Cells: []Cell{}}
		for _, v := range cells {
			cell := Cell{Null: v.Kind == db.Null}
			if !cell.Null {
				cell.Text = cut(shown(v, dialect, maxCell))
			}
			row.Cells = append(row.Cells, cell)
		}
		rows = append(rows, row)
	}
	return rows
}

// widths is how many characters each column needs, judged by its first rows.
func widths(columns []db.Column, rows []Row) []int {
	out := make([]int, len(columns))
	for i, c := range columns {
		out[i] = utf8.RuneCountInString(c.Name)
		for _, row := range rows[:min(len(rows), sampled)] {
			out[i] = max(out[i], utf8.RuneCountInString(row.Cells[i].Text))
		}
	}
	return out
}

func abs(n int) int { return max(n, -n) }

// Count is how many rows pass the filter. On a large table it takes a while, so
// the rows do not wait for it.
func (s *Service) Count(ctx context.Context, r Ref, where string) (int, error) {
	s.mu.Lock()
	if s.sample() {
		defer s.mu.Unlock()
		ids, err := s.table(r).View(where)
		return len(ids), err
	}
	d := s.live[r.Conn]
	s.mu.Unlock()
	if d == nil {
		return 0, errNotConnected
	}
	n, err := d.CountRows(ctx, tableQuery(r, where))
	return int(n), err
}

// CloseTable lets go of a closed tab's rows.
func (s *Service) CloseTable(r Ref) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.fetched, key(r))
}

// row finds a row that was read. The lock must be held.
func (s *Service) row(r Ref, id int) (*fetched, []db.Value, error) {
	if f := s.fetched[key(r)]; f != nil {
		for at, rows := range f.blocks {
			if id >= at && id < at+len(rows) {
				return f, rows[id-at], nil
			}
		}
	}
	return nil, nil, errors.New("that row is no longer loaded")
}

func (s *Service) serverValue(r Ref, id, col int) (Cell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, values, err := s.row(r, id)
	if err != nil || col < 0 || col >= len(values) {
		return Cell{}, errors.New("that row is no longer loaded")
	}
	// An edited cell is read back as it was edited, whole.
	if st := s.staged[key(r)]; st != nil && len(f.keyAt) > 0 {
		if sr := st.rows[rowKey(f.keyCells(values))]; sr != nil {
			for _, c := range sr.sets {
				if f.column(c.Column) == col {
					return Cell{Text: c.Text, Null: c.Null, Edited: true}, nil
				}
			}
		}
	}
	if v := values[col]; v.Kind != db.Null {
		return Cell{Text: shown(v, s.dialect(r.Conn), 0)}, nil
	}
	return Cell{Null: true}, nil
}

// serverInsert writes a read row as an INSERT. Every value is a quoted literal
// of the server's own text, which the column's type reads back.
func (s *Service) serverInsert(r Ref, id int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, values, err := s.row(r, id)
	if err != nil {
		return "", err
	}
	dialect := s.dialect(r.Conn)
	t := &model.Table{Schema: s.namespace(r), Name: r.Name}
	row := &model.Row{}
	for i, v := range values {
		t.Columns = append(t.Columns, model.Column{Name: f.columns[i].Name, Type: "text"})
		value := model.Text(shown(v, dialect, 0))
		switch {
		case v.Kind == db.Null:
			value = model.Null
		case v.Kind == db.Bytes && dialect == model.MySQL:
			value = model.Value{Text: "X'" + hex.EncodeToString([]byte(v.Text)) + "'", Raw: true}
		}
		row.Values = append(row.Values, value)
	}
	return t.Insert(row, dialect), nil
}
