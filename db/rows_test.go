package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func texts(b Block, column int) string {
	var out []string
	for _, r := range b.Rows {
		out = append(out, r[column].Text)
	}
	return strings.Join(out, ",")
}

// browsing is what both drivers must do with a table of ids 1 to 5.
func browsing(t *testing.T, d Driver, q TableQuery) {
	t.Helper()
	read := func(change func(*TableQuery)) Block {
		t.Helper()
		with := q
		change(&with)
		b, err := d.ReadRows(ctx, with)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := read(func(q *TableQuery) {})
	if len(b.Columns) != 3 || b.Columns[0].Name != "id" || !b.Columns[0].Numeric || b.Columns[1].Numeric {
		t.Fatalf("%+v", b.Columns)
	}
	// Without a sort the primary key keeps blocks from overlapping.
	if got := texts(b, 0); got != "1,2,3,4,5" {
		t.Error("order", got)
	}
	if got := texts(read(func(q *TableQuery) { q.Offset, q.Limit = 2, 2 }), 0); got != "3,4" {
		t.Error("block", got)
	}
	if got := texts(read(func(q *TableQuery) { q.Sort, q.Desc = "name", true }), 0); got != "5,1,3,2,4" {
		t.Error("sorted, ties by key", got)
	}
	// A comment at the end of a filter must not swallow what follows it.
	filtered := func(q *TableQuery) { q.Where, q.Limit = "id > 1 AND id < 5 -- the middle", 2 }
	if got := texts(read(filtered), 0); got != "2,3" {
		t.Error("filter", got)
	}
	with := q
	filtered(&with)
	if n, err := d.CountRows(ctx, with); err != nil || n != 3 {
		t.Error("count", n, err)
	}
	if n, err := d.CountRows(ctx, q); err != nil || n != 5 {
		t.Error("count all", n, err)
	}

	var se *ServerError
	for _, where := range []string{"nope = 1", "1=1); DROP TABLE " + q.Table + "; SELECT (1"} {
		with = q
		with.Where = where
		if _, err := d.ReadRows(ctx, with); !errors.As(err, &se) {
			t.Error(where, err)
		}
		if _, err := d.CountRows(ctx, with); !errors.As(err, &se) {
			t.Error(where, err)
		}
	}
	// The filter could not add a statement: the table is still there.
	if n, err := d.CountRows(ctx, q); err != nil || n != 5 {
		t.Fatal("the filter ran a second statement", n, err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.ReadRows(cancelled, q); !errors.Is(err, ErrCancelled) {
		t.Error("already cancelled", err)
	}
	if _, err := d.CountRows(cancelled, q); !errors.Is(err, ErrCancelled) {
		t.Error("already cancelled", err)
	}
}

// stops checks that a slow read ends on the server when it is given up.
func stops(t *testing.T, d Driver, q TableQuery, sleep string) {
	t.Helper()
	q.Where = sleep
	soon, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := d.ReadRows(soon, q); !errors.Is(err, ErrCancelled) {
		t.Error("read", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Error("not stopped", took)
	}
	q.Where = ""
	if b, err := d.ReadRows(ctx, q); err != nil || len(b.Rows) != 5 {
		t.Error("the connection did not survive", err)
	}
}

func TestPostgresRows(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		p := postgres(t, port)
		run(t, p, `DROP SCHEMA IF EXISTS "Rows" CASCADE; CREATE SCHEMA "Rows";
		CREATE TYPE "Rows".mood AS ENUM ('ok');
		CREATE TABLE "Rows"."T t" (id int PRIMARY KEY, name text, tags "Rows".mood[]);
		INSERT INTO "Rows"."T t" VALUES (3, 'b', '{ok}'), (1, 'b', NULL), (5, 'c', NULL), (2, 'a', NULL), (4, NULL, NULL);
		UPDATE "Rows"."T t" SET name = 'a' WHERE id = 4;
		CREATE VIEW "Rows".v AS SELECT * FROM "Rows"."T t"`)
		q := TableQuery{Schema: "Rows", Table: "T t", Limit: 100}
		browsing(t, p, q)
		stops(t, p, q, "pg_sleep(20) IS NULL")
		// Arrays keep the server's own text, and user types their name.
		b, err := p.ReadRows(ctx, TableQuery{Database: "rowlark_test", Schema: "Rows", Table: "T t", Where: "id = 3", Limit: 1})
		if err != nil || b.Rows[0][2].Text != "{ok}" || !strings.Contains(b.Columns[2].Type, "mood") {
			t.Error(b, err)
		}
		if b, err := p.ReadRows(ctx, TableQuery{Schema: "Rows", Table: "v", Limit: 10}); err != nil || len(b.Rows) != 5 {
			t.Error("a view", err)
		}
		var se *ServerError
		if _, err := p.ReadRows(ctx, TableQuery{Schema: "Rows", Table: "missing", Limit: 1}); !errors.As(err, &se) {
			t.Error("missing table", err)
		}
		// Another database is read over a connection to it.
		if _, err := p.ReadRows(ctx, TableQuery{Database: "postgres", Schema: "Rows", Table: "T t", Limit: 1}); !errors.As(err, &se) {
			t.Error("read the wrong database", err)
		}
		if _, err := p.ReadRows(ctx, TableQuery{Database: "no_such", Schema: "public", Table: "x", Limit: 1}); err == nil {
			t.Error("missing database")
		}
		run(t, p, `DROP SCHEMA "Rows" CASCADE`)
	}
}

func TestMySQLRows(t *testing.T) {
	needServers(t)
	for _, port := range myPorts {
		m := mysqlAt(t, port)
		run(t, m, `DROP TABLE IF EXISTS rows_t; CREATE TABLE rows_t (id int PRIMARY KEY, name varchar(10), big bigint unsigned);
		INSERT INTO rows_t VALUES (3,'b',18446744073709551615), (1,'b',NULL), (5,'c',NULL), (2,'a',NULL), (4,'a',NULL)`)
		q := TableQuery{Database: "rowlark_test", Table: "rows_t", Limit: 100}
		browsing(t, m, q)
		stops(t, m, q, "SLEEP(20) = 1")
		b, err := m.ReadRows(ctx, TableQuery{Database: "rowlark_test", Table: "rows_t", Where: "id = 3", Limit: 1})
		if err != nil || b.Rows[0][2].Text != "18446744073709551615" || !b.Columns[2].Numeric {
			t.Error(b, err)
		}
		var se *ServerError
		if _, err := m.ReadRows(ctx, TableQuery{Database: "rowlark_test", Table: "missing", Limit: 1}); !errors.As(err, &se) {
			t.Error("missing table", err)
		}
		run(t, m, "DROP TABLE rows_t")
	}
}

// Closing must not wait for a slow read to finish by itself.
func TestCloseStopsReads(t *testing.T) {
	needServers(t)
	for _, c := range []struct {
		d     Driver
		q     TableQuery
		sleep string
	}{
		{postgres(t, pgPorts[2]), TableQuery{Schema: "pg_catalog", Table: "pg_database"}, "pg_sleep(20) IS NULL"},
		{mysqlAt(t, myPorts[0]), TableQuery{Database: "information_schema", Table: "SCHEMATA"}, "SLEEP(20) = 1"},
	} {
		c.q.Where, c.q.Limit = c.sleep, 1
		done := make(chan error)
		go func() { _, err := c.d.ReadRows(ctx, c.q); done <- err }()
		time.Sleep(500 * time.Millisecond)
		start := time.Now()
		c.d.Close()
		if err := <-done; err == nil || time.Since(start) > 5*time.Second {
			t.Error("close waited for the read", err, time.Since(start))
		}
		if _, err := c.d.ReadRows(ctx, c.q); err == nil {
			t.Error("read after close")
		}
	}
}
