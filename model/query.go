package model

import (
	"cmp"
	"errors"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Everything in this file except Destructive stands in for the database while
// the app runs on sample data. It goes away when real drivers arrive.

var condition = regexp.MustCompile(`(?i)^\s*(\w+)\s*(<>|!=|>=|<=|=|>|<)\s*(.+?)\s*$`)
var and = regexp.MustCompile(`(?i)\s+and\s+`)

// sortKey is a cell read once, so that sorting a large table does not parse the
// same text again at every comparison.
type sortKey struct {
	text   string
	near   float64 // the nearest float, only to settle most comparisons quickly
	number bool
}

func keyOf(text string) sortKey {
	// Most text is not a number, and failing to parse it is slow: look first.
	if text == "" || !strings.ContainsRune("0123456789+-.", rune(text[0])) {
		return sortKey{text: text}
	}
	f, err := strconv.ParseFloat(text, 64)
	return sortKey{text, f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)}
}

// compare orders two keys, exactly when both are numbers. Rounding never swaps
// the order of two numbers, so floats that differ give the true answer; only
// when they are the same is the whole text read.
func (a sortKey) compare(b sortKey) int {
	switch {
	case a.text == b.text:
		return 0
	case !a.number || !b.number:
		return cmp.Compare(a.text, b.text)
	case a.near != b.near:
		return cmp.Compare(a.near, b.near)
	}
	x, okA := new(big.Rat).SetString(a.text)
	y, okB := new(big.Rat).SetString(b.text)
	if okA && okB {
		return x.Cmp(y)
	}
	return cmp.Compare(a.text, b.text)
}

func compare(a, b string) int { return keyOf(a).compare(keyOf(b)) }

// View returns the positions in t.Rows of the rows to display, filtered then
// sorted. sortCol < 0 means unsorted. A filter it cannot read keeps every row.
func (t *Table) View(where string, sortCol int, desc bool) ([]int, error) {
	type test struct {
		col     int
		op, val string
	}
	var tests []test
	if strings.TrimSpace(where) != "" {
		for _, part := range and.Split(where, -1) {
			m := condition.FindStringSubmatch(part)
			if m == nil {
				return t.every(), errors.New("sample data understands: column op value [AND ...]")
			}
			col := slices.IndexFunc(t.Columns, func(c Column) bool { return c.Name == m[1] })
			if col < 0 {
				return t.every(), errors.New("unknown column " + strconv.Quote(m[1]))
			}
			tests = append(tests, test{col, m[2], strings.Trim(m[3], "'")})
		}
	}
	out := []int{}
	for i, r := range t.Rows {
		keep := true
		for _, f := range tests {
			v := r.Get(f.col)
			n := compare(v.Text, f.val)
			ok := map[string]bool{"=": n == 0, "<>": n != 0, "!=": n != 0, ">": n > 0, "<": n < 0, ">=": n >= 0, "<=": n <= 0}[f.op]
			keep = keep && ok && !v.Null
		}
		if keep || r.New {
			out = append(out, i)
		}
	}
	if sortCol >= 0 && sortCol < len(t.Columns) {
		keys := make([]sortKey, len(t.Rows))
		for _, i := range out {
			keys[i] = keyOf(t.Rows[i].Get(sortCol).Text)
		}
		slices.SortStableFunc(out, func(a, b int) int {
			n := keys[a].compare(keys[b])
			if desc {
				return -n
			}
			return n
		})
	}
	return out, nil
}

func (t *Table) every() []int {
	all := make([]int, len(t.Rows))
	for i := range all {
		all[i] = i
	}
	return all
}

var selectAll = regexp.MustCompile(`(?i)^select \* from (?:\w+\.)?(\w+)(?: limit (\d+))?$`)

// ParseSample recognises the only query the sample data can answer.
func ParseSample(sql string) (table string, limit int, ok bool) {
	q := strings.TrimRight(strings.Join(strings.Fields(sql), " "), "; ")
	m := selectAll.FindStringSubmatch(q)
	if m == nil {
		return "", 0, false
	}
	limit = -1
	if m[2] != "" {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return "", 0, false
		}
		limit = n
	}
	return m[1], limit, true
}

var plain = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Qualified names an object in SQL the app writes for the user, quoting any
// part that is not a plain lower-case word. schema may be empty.
func Qualified(schema, name string, d Dialect) string {
	part := func(s string) string {
		if plain.MatchString(s) {
			return s
		}
		return quoteIdent(s, d)
	}
	if schema == "" {
		return part(name)
	}
	return part(schema) + "." + part(name)
}

var comments = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/`)
var hasWhere = regexp.MustCompile(`(?i)\bwhere\b`)

// Destructive returns why a statement deserves a Confirm | Cancel prompt, or "".
// It only drives a prompt and never blocks anything.
func Destructive(sql string) string {
	for _, stmt := range strings.Split(comments.ReplaceAllString(sql, " "), ";") {
		words := strings.Fields(strings.ToUpper(stmt))
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "DROP":
			return "DROP removes the object and everything in it."
		case "TRUNCATE":
			return "TRUNCATE deletes every row."
		case "DELETE":
			if !hasWhere.MatchString(stmt) {
				return "DELETE without WHERE deletes every row."
			}
		case "UPDATE":
			if !hasWhere.MatchString(stmt) {
				return "UPDATE without WHERE changes every row."
			}
		}
	}
	return ""
}
