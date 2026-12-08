// Package model holds the UI-independent state: tables, staged edits and SQL text.
// Values are strings exactly as the server would send them; a nil pointer is NULL.
package model

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type Column struct {
	Name, Type string
	Nullable   bool
}

// Numeric says whether the column is right-aligned and sorted as a number.
func (c Column) Numeric() bool {
	return c.Type == "bigint" || c.Type == "int" || strings.HasPrefix(c.Type, "numeric")
}

// Value is a cell. Default means "not set, let the server decide" (new rows only).
type Value struct {
	Text    string
	Null    bool
	Default bool
	Raw     bool // Text is already SQL, such as X'ff'
}

func Text(s string) Value { return Value{Text: s} }

var (
	Null    = Value{Null: true}
	Default = Value{Default: true}
)

func (v Value) String() string {
	switch {
	case v.Null:
		return "NULL"
	case v.Default:
		return "DEFAULT"
	}
	return v.Text
}

type Row struct {
	Values  []Value
	Edits   map[int]Value // staged changes by column
	New     bool
	Deleted bool
}

// Get returns the cell as the user currently sees it.
func (r *Row) Get(c int) Value {
	if v, ok := r.Edits[c]; ok {
		return v
	}
	return r.Values[c]
}

// Table is one table's loaded rows. The first column is treated as the primary key.
type Table struct {
	Schema  string // written before the name in SQL, when set
	Name    string
	Columns []Column
	Rows    []*Row
}

// Set stages a value. Setting a cell back to its original removes the change.
func (t *Table) Set(r *Row, c int, v Value) {
	if r.New {
		r.Values[c] = v
		return
	}
	if v == r.Values[c] {
		delete(r.Edits, c)
		return
	}
	if r.Edits == nil {
		r.Edits = map[int]Value{}
	}
	r.Edits[c] = v
}

func (t *Table) AddRow() *Row {
	r := &Row{New: true, Values: make([]Value, len(t.Columns))}
	for i := range r.Values {
		r.Values[i] = Default
	}
	t.Rows = append(t.Rows, r)
	return r
}

// Duplicate copies a row, leaving the primary key for the server to assign.
func (t *Table) Duplicate(src *Row) *Row {
	r := t.AddRow()
	for i := 1; i < len(t.Columns); i++ {
		r.Values[i] = src.Get(i)
	}
	return r
}

// ToggleDelete marks or unmarks a row; a new row is simply dropped.
func (t *Table) ToggleDelete(r *Row) {
	if r.New {
		t.Rows = slices.DeleteFunc(t.Rows, func(x *Row) bool { return x == r })
		return
	}
	r.Deleted = !r.Deleted
}

// Pending counts staged changes.
func (t *Table) Pending() int {
	n := 0
	for _, r := range t.Rows {
		n += len(r.Edits)
		if r.New {
			n++
		}
		if r.Deleted {
			n++
		}
	}
	return n
}

func (t *Table) Discard() {
	t.Rows = slices.DeleteFunc(t.Rows, func(r *Row) bool { return r.New })
	for _, r := range t.Rows {
		r.Edits, r.Deleted = nil, false
	}
}

// Apply accepts the staged changes into the sample data (there is no server yet).
func (t *Table) Apply() {
	t.Rows = slices.DeleteFunc(t.Rows, func(r *Row) bool { return r.Deleted })
	next := int64(0)
	for _, r := range t.Rows {
		if n, err := strconv.ParseInt(r.Values[0].Text, 10, 64); err == nil && n > next {
			next = n
		}
	}
	for _, r := range t.Rows {
		if len(r.Edits) > 0 {
			// A query result may still hold the old values.
			r.Values = slices.Clone(r.Values)
		}
		for c, v := range r.Edits {
			r.Values[c] = v
		}
		r.Edits = nil
		if r.New && r.Values[0].Default {
			next++
			r.Values[0] = Text(strconv.FormatInt(next, 10))
		}
		r.New = false
	}
}

type Dialect int

const (
	Postgres Dialect = iota
	MySQL
)

func quoteIdent(s string, d Dialect) string {
	q := `"`
	if d == MySQL {
		q = "`"
	}
	return q + strings.ReplaceAll(s, q, q+q) + q
}

// literal renders a value as text with an explicit cast, never reformatting it.
func literal(v Value, typ string, d Dialect) string {
	if v.Null {
		return "NULL"
	}
	if v.Raw {
		return v.Text
	}
	s := strings.ReplaceAll(v.Text, "'", "''")
	if d == MySQL {
		// MySQL treats backslash as an escape inside strings.
		s = strings.ReplaceAll(s, `\`, `\\`)
	}
	q := "'" + s + "'"
	if typ == "text" {
		return q
	}
	if d == Postgres {
		return q + "::" + typ
	}
	switch {
	case strings.HasPrefix(typ, "numeric"):
		return "CAST(" + q + " AS DECIMAL" + strings.TrimPrefix(typ, "numeric") + ")"
	case typ == "timestamptz":
		return "CAST(" + q + " AS DATETIME)"
	case typ == "bigint" || typ == "int":
		return "CAST(" + q + " AS SIGNED)"
	case typ == "boolean":
		if v.Text == "true" {
			return "TRUE"
		}
		if v.Text == "false" {
			return "FALSE"
		}
	}
	return q
}

// Insert builds an INSERT for one row.
func (t *Table) Insert(r *Row, d Dialect) string {
	var cols, vals []string
	for i, c := range t.Columns {
		if v := r.Get(i); !v.Default {
			cols = append(cols, quoteIdent(c.Name, d))
			vals = append(vals, literal(v, c.Type, d))
		}
	}
	name := quoteIdent(t.Name, d)
	if t.Schema != "" {
		name = quoteIdent(t.Schema, d) + "." + name
	}
	if len(cols) == 0 {
		if d == MySQL {
			return "INSERT INTO " + name + " () VALUES ();"
		}
		return "INSERT INTO " + name + " DEFAULT VALUES;"
	}
	return fmt.Sprintf("INSERT INTO %s (%s)\nVALUES (%s);", name, strings.Join(cols, ", "), strings.Join(vals, ", "))
}

// Statements is the SQL shown by "Review SQL".
func (t *Table) Statements(d Dialect) []string {
	var out []string
	name := quoteIdent(t.Name, d)
	for _, r := range t.Rows {
		if r.New {
			out = append(out, t.Insert(r, d))
			continue
		}
		where := "WHERE " + quoteIdent(t.Columns[0].Name, d) + " = " + literal(r.Values[0], t.Columns[0].Type, d) + ";"
		if r.Deleted {
			out = append(out, "DELETE FROM "+name+" "+where)
			continue
		}
		var sets []string
		for i, c := range t.Columns {
			if v, ok := r.Edits[i]; ok {
				sets = append(sets, quoteIdent(c.Name, d)+" = "+literal(v, c.Type, d))
			}
		}
		if len(sets) > 0 {
			out = append(out, "UPDATE "+name+" SET "+strings.Join(sets, ", ")+"\n"+where)
		}
	}
	return out
}
