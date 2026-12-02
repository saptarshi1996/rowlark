package model

import (
	"cmp"
	"errors"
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

// compare orders two cell texts, exactly (no floats) when both are numbers.
func compare(a, b string) int {
	x, okA := new(big.Rat).SetString(a)
	y, okB := new(big.Rat).SetString(b)
	if okA && okB {
		return x.Cmp(y)
	}
	return cmp.Compare(a, b)
}

// View returns the rows to display, filtered then sorted. sortCol < 0 means unsorted.
func (t *Table) View(where string, sortCol int, desc bool) ([]*Row, error) {
	type test struct {
		col     int
		op, val string
	}
	var tests []test
	if strings.TrimSpace(where) != "" {
		for _, part := range and.Split(where, -1) {
			m := condition.FindStringSubmatch(part)
			if m == nil {
				return t.Rows, errors.New("sample data understands: column op value [AND ...]")
			}
			col := slices.IndexFunc(t.Columns, func(c Column) bool { return c.Name == m[1] })
			if col < 0 {
				return t.Rows, errors.New("unknown column " + strconv.Quote(m[1]))
			}
			tests = append(tests, test{col, m[2], strings.Trim(m[3], "'")})
		}
	}
	var out []*Row
	for _, r := range t.Rows {
		keep := true
		for _, f := range tests {
			v := r.Get(f.col)
			n := compare(v.Text, f.val)
			ok := map[string]bool{"=": n == 0, "<>": n != 0, "!=": n != 0, ">": n > 0, "<": n < 0, ">=": n >= 0, "<=": n <= 0}[f.op]
			keep = keep && ok && !v.Null
		}
		if keep || r.New {
			out = append(out, r)
		}
	}
	if sortCol >= 0 && sortCol < len(t.Columns) {
		slices.SortStableFunc(out, func(a, b *Row) int {
			n := compare(a.Get(sortCol).Text, b.Get(sortCol).Text)
			if desc {
				return -n
			}
			return n
		})
	}
	return out, nil
}

var selectAll = regexp.MustCompile(`(?i)^select \* from (\w+)(?: limit (\d+))?$`)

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
