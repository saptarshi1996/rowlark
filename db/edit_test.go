package db

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func cellOf(column, text string) CellText { return CellText{Column: column, Text: text} }
func nullOf(column string) CellText       { return CellText{Column: column, Null: true} }

// rowOf reads one row of the edit table by id, as the texts the server gave.
func rowOf(t *testing.T, d Driver, q TableQuery, id string) []string {
	t.Helper()
	q.Where, q.Limit = "id = "+id, 10
	b, err := d.ReadRows(ctx, q)
	if err != nil || len(b.Rows) != 1 {
		t.Fatal("reading", id, len(b.Rows), err)
	}
	out := make([]string, len(b.Rows[0]))
	for i, v := range b.Rows[0] {
		out[i] = v.Text
		if v.Kind == Null {
			out[i] = "NULL"
		}
	}
	return out
}

// editing is what both drivers must do with a table of columns id (the key,
// a bigint), name, amount (two decimals) and note (never NULL), holding
// 9007199254740993 and 9007199254740992, which no float64 can tell apart.
func editing(t *testing.T, d Driver, q EditQuery, read TableQuery, column func(string) string) {
	t.Helper()
	const high, low = "9007199254740993", "9007199254740992"
	edit := func(rows ...RowEdit) error {
		with := q
		with.Rows = rows
		return d.ApplyEdits(ctx, with)
	}
	key := func(id string) []CellText { return []CellText{cellOf("id", id)} }

	b, err := d.ReadRows(ctx, TableQuery{Database: read.Database, Schema: read.Schema, Table: read.Table, Limit: 1})
	if err != nil || len(b.Key) != 1 || b.Key[0] != "id" {
		t.Fatal("the key", b.Key, err)
	}

	// Several rows and columns at once. The neighbour above 2^53 is untouched.
	err = edit(
		RowEdit{Key: key(high), Set: []CellText{cellOf("name", `it's a "name" \ ; DROP TABLE x; --`), cellOf("amount", "2.50")}},
		RowEdit{Key: key("5"), Set: []CellText{nullOf("name")}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := rowOf(t, d, read, high); got[1] != `it's a "name" \ ; DROP TABLE x; --` || got[2] != "2.50" || got[3] != "x" {
		t.Error("edited", got)
	}
	if got := rowOf(t, d, read, low); got[1] != "b" || got[2] != "0.10" {
		t.Error("the row next to it changed", got)
	}
	if got := rowOf(t, d, read, "5"); got[1] != "NULL" {
		t.Error("NULL", got)
	}

	// A value set to what it already is is not a missing row.
	if err := edit(RowEdit{Key: key(low), Set: []CellText{cellOf("name", "b")}}); err != nil {
		t.Error("same value", err)
	}

	// All or nothing: the second row fails, so the first is not kept.
	var applied *ApplyError
	err = edit(
		RowEdit{Key: key(low), Set: []CellText{cellOf("name", "never")}},
		RowEdit{Key: key("5"), Set: []CellText{cellOf("amount", "not a number")}},
	)
	if !errors.As(err, &applied) || applied.Row != 1 {
		t.Fatal("bad value", err)
	}
	if got := rowOf(t, d, read, low); got[1] != "b" {
		t.Error("not rolled back", got)
	}

	// The server's own rules: NOT NULL, and a key that is taken.
	err = edit(RowEdit{Key: key("5"), Set: []CellText{nullOf("note")}})
	if !errors.As(err, &applied) || applied.Row != 0 || applied.Column != column("note") {
		t.Error("not null", err, applied)
	}
	err = edit(RowEdit{Key: key("5"), Set: []CellText{cellOf("id", low)}})
	if !errors.As(err, &applied) || applied.Row != 0 {
		t.Error("duplicate key", err)
	}
	var se *ServerError
	if !errors.As(err, &se) {
		t.Error("the server's own error", err)
	}

	// A key can be changed, and then the old one finds nothing.
	if err := edit(RowEdit{Key: key("5"), Set: []CellText{cellOf("id", "50")}}); err != nil {
		t.Fatal("changing a key", err)
	}
	err = edit(RowEdit{Key: key("5"), Set: []CellText{cellOf("name", "late")}})
	if !errors.As(err, &applied) || applied.Row != 0 || !errors.Is(err, errGone) {
		t.Error("a row that is gone", err)
	}

	// The key must be the table's, and the columns must exist.
	for name, row := range map[string]RowEdit{
		"wrong key column": {Key: []CellText{cellOf("name", "b")}, Set: []CellText{cellOf("note", "z")}},
		"key is NULL":      {Key: []CellText{nullOf("id")}, Set: []CellText{cellOf("note", "z")}},
		"nothing to set":   {Key: key(low)},
		"unknown column":   {Key: key(low), Set: []CellText{cellOf("nope", "z")}},
	} {
		if err := edit(row); !errors.As(err, &applied) {
			t.Error(name, err)
		}
	}
	if err := edit(); err != nil {
		t.Error("no edits", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	with := q
	with.Rows = []RowEdit{{Key: key(low), Set: []CellText{cellOf("note", "z")}}}
	if err := d.ApplyEdits(cancelled, with); !errors.Is(err, ErrCancelled) {
		t.Error("already cancelled", err)
	}
	if got := rowOf(t, d, read, low); got[3] != "y" {
		t.Error("a cancelled edit changed something", got)
	}
}

func TestPostgresEdits(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		p := postgres(t, port)
		run(t, p, `DROP SCHEMA IF EXISTS "Edits" CASCADE; CREATE SCHEMA "Edits";
		CREATE TABLE "Edits"."E t" (id bigint PRIMARY KEY, name text, amount numeric(12,2), note text NOT NULL DEFAULT '');
		INSERT INTO "Edits"."E t" VALUES (9007199254740993, 'a', 1.10, 'x'), (9007199254740992, 'b', 0.10, 'y'), (5, 'c', 3, 'z');
		CREATE TABLE "Edits".loose (id int, v text);
		CREATE TABLE "Edits".pair (a int, b text, v text, PRIMARY KEY (a, b));
		INSERT INTO "Edits".pair VALUES (1, 'x', 'one'), (1, 'y', 'two');
		CREATE VIEW "Edits".v AS SELECT * FROM "Edits"."E t"`)
		read := TableQuery{Schema: "Edits", Table: "E t"}
		editing(t, p, EditQuery{Schema: "Edits", Table: "E t"}, read, func(c string) string { return c })

		// No key, a view, a missing table: nothing to tell rows apart by.
		for _, table := range []string{"loose", "v"} {
			b, err := p.ReadRows(ctx, TableQuery{Schema: "Edits", Table: table, Limit: 1})
			if err != nil || len(b.Key) != 0 {
				t.Error(table, b.Key, err)
			}
		}
		var applied *ApplyError
		err := p.ApplyEdits(ctx, EditQuery{Schema: "Edits", Table: "loose", Rows: []RowEdit{{Key: []CellText{cellOf("id", "1")}, Set: []CellText{cellOf("v", "z")}}}})
		if !errors.As(err, &applied) || !strings.Contains(err.Error(), "no primary key") {
			t.Error("no key", err)
		}
		if err := p.ApplyEdits(ctx, EditQuery{Schema: "Edits", Table: "missing", Rows: []RowEdit{{Key: []CellText{cellOf("id", "1")}, Set: []CellText{cellOf("v", "z")}}}}); err == nil {
			t.Error("a missing table")
		}

		// A key of two columns names a row by both.
		if err := p.ApplyEdits(ctx, EditQuery{Schema: "Edits", Table: "pair", Rows: []RowEdit{{
			Key: []CellText{cellOf("a", "1"), cellOf("b", "y")}, Set: []CellText{cellOf("v", "changed")}}}}); err != nil {
			t.Fatal(err)
		}
		b, err := p.ReadRows(ctx, TableQuery{Schema: "Edits", Table: "pair", Limit: 10})
		if err != nil || texts(b, 2) != "one,changed" || strings.Join(b.Key, ",") != "a,b" {
			t.Error("two-column key", texts(b, 2), b.Key, err)
		}

		// The SQL shown to the user is what is sent, with the values written in.
		sql, err := p.EditSQL(ctx, EditQuery{Schema: "Edits", Table: "E t", Rows: []RowEdit{
			{Key: []CellText{cellOf("id", "9007199254740993")}, Set: []CellText{cellOf("name", "it's"), nullOf("amount")}},
			{Key: []CellText{cellOf("id", "5")}, Set: []CellText{cellOf("amount", "0.10")}},
		}})
		want := []string{"BEGIN;",
			`UPDATE "Edits"."E t" SET "name" = 'it''s'::text, "amount" = NULL WHERE "id" = '9007199254740993'::bigint;`,
			`UPDATE "Edits"."E t" SET "amount" = '0.10'::numeric(12,2) WHERE "id" = '5'::bigint;`,
			"COMMIT;"}
		if err != nil || !slices.Equal(sql, want) {
			t.Errorf("%q %v", sql, err)
		}
		if _, err := p.EditSQL(ctx, EditQuery{Schema: "Edits", Table: "loose", Rows: []RowEdit{{Key: []CellText{cellOf("id", "1")}, Set: []CellText{cellOf("v", "z")}}}}); err == nil {
			t.Error("no key")
		}
		shown, err := p.ReadSQL(ctx, TableQuery{Schema: "Edits", Table: "E t", Where: "name <> 'q'", Limit: 200, Offset: 400})
		wantRead := "SELECT * FROM \"Edits\".\"E t\" WHERE (\nname <> 'q'\n) ORDER BY \"id\" LIMIT 200 OFFSET 400;"
		if err != nil || shown != wantRead {
			t.Errorf("%q %v", shown, err)
		}
		run(t, p, `DROP SCHEMA "Edits" CASCADE`)
	}
}

func TestMySQLEdits(t *testing.T) {
	needServers(t)
	for _, port := range myPorts {
		m := mysqlAt(t, port)
		run(t, m, `DROP TABLE IF EXISTS edit_t; DROP TABLE IF EXISTS edit_loose; DROP TABLE IF EXISTS edit_pair;
		CREATE TABLE edit_t (id bigint PRIMARY KEY, name varchar(100), amount decimal(12,2), note varchar(10) NOT NULL DEFAULT '');
		INSERT INTO edit_t VALUES (9007199254740993, 'a', 1.10, 'x'), (9007199254740992, 'b', 0.10, 'y'), (5, 'c', 3, 'z');
		CREATE TABLE edit_loose (id int, v text);
		CREATE TABLE edit_pair (a int, b varchar(5), v varchar(10), PRIMARY KEY (a, b));
		INSERT INTO edit_pair VALUES (1, 'x', 'one'), (1, 'y', 'two')`)
		read := TableQuery{Database: "rowlark_test", Table: "edit_t"}
		editing(t, m, EditQuery{Database: "rowlark_test", Table: "edit_t"}, read, func(string) string { return "" })

		b, err := m.ReadRows(ctx, TableQuery{Database: "rowlark_test", Table: "edit_loose", Limit: 1})
		if err != nil || len(b.Key) != 0 {
			t.Error("no key", b.Key, err)
		}
		var applied *ApplyError
		err = m.ApplyEdits(ctx, EditQuery{Database: "rowlark_test", Table: "edit_loose", Rows: []RowEdit{{Key: []CellText{cellOf("id", "1")}, Set: []CellText{cellOf("v", "z")}}}})
		if !errors.As(err, &applied) || !strings.Contains(err.Error(), "no primary key") {
			t.Error("no key", err)
		}
		if err := m.ApplyEdits(ctx, EditQuery{Database: "rowlark_test", Table: "missing", Rows: []RowEdit{{Key: []CellText{cellOf("id", "1")}, Set: []CellText{cellOf("v", "z")}}}}); err == nil {
			t.Error("a missing table")
		}
		if err := m.ApplyEdits(ctx, EditQuery{Database: "rowlark_test", Table: "edit_pair", Rows: []RowEdit{{
			Key: []CellText{cellOf("a", "1"), cellOf("b", "y")}, Set: []CellText{cellOf("v", "changed")}}}}); err != nil {
			t.Fatal(err)
		}
		b, err = m.ReadRows(ctx, TableQuery{Database: "rowlark_test", Table: "edit_pair", Limit: 10})
		if err != nil || texts(b, 2) != "one,changed" || strings.Join(b.Key, ",") != "a,b" {
			t.Error("two-column key", texts(b, 2), b.Key, err)
		}

		sql, err := m.EditSQL(ctx, EditQuery{Database: "rowlark_test", Table: "edit_t", Rows: []RowEdit{
			{Key: []CellText{cellOf("id", "9007199254740993")}, Set: []CellText{cellOf("name", `it's a \ b`), nullOf("amount")}},
			{Key: []CellText{cellOf("id", "5")}, Set: []CellText{cellOf("amount", "0.10")}},
		}})
		want := []string{"START TRANSACTION;",
			"UPDATE `rowlark_test`.`edit_t` SET `name` = 'it''s a \\\\ b', `amount` = NULL WHERE `id` = CAST('9007199254740993' AS SIGNED);",
			"UPDATE `rowlark_test`.`edit_t` SET `amount` = '0.10' WHERE `id` = CAST('5' AS SIGNED);",
			"COMMIT;"}
		if err != nil || !slices.Equal(sql, want) {
			t.Errorf("%q %v", sql, err)
		}
		if _, err := m.EditSQL(ctx, EditQuery{Database: "rowlark_test", Table: "edit_loose", Rows: []RowEdit{{Key: []CellText{cellOf("id", "1")}, Set: []CellText{cellOf("v", "z")}}}}); err == nil {
			t.Error("no key")
		}
		shown, err := m.ReadSQL(ctx, TableQuery{Database: "rowlark_test", Table: "edit_t", Where: "name <> 'q'", Limit: 200})
		wantRead := "SELECT * FROM `rowlark_test`.`edit_t` WHERE (\nname <> 'q'\n) ORDER BY `id` LIMIT 200 OFFSET 0;"
		if err != nil || shown != wantRead {
			t.Errorf("%q %v", shown, err)
		}
		run(t, m, "DROP TABLE edit_t; DROP TABLE edit_loose; DROP TABLE edit_pair")
	}
}

func TestMySQLKeyParam(t *testing.T) {
	for typ, want := range map[string]string{
		"bigint": "CAST(? AS SIGNED)", "int(11)": "CAST(? AS SIGNED)", "bigint unsigned": "CAST(? AS UNSIGNED)",
		"decimal(12,2)": "CAST(? AS DECIMAL(12,2))", "decimal(10,0) unsigned zerofill": "CAST(? AS DECIMAL(10,0))", "decimal": "CAST(? AS DECIMAL)",
		"varchar(20)": "?", "char(36)": "?", "date": "?",
	} {
		if got := mysqlKeyParam(typ); got != want {
			t.Errorf("%s: %s, want %s", typ, got, want)
		}
	}
}
