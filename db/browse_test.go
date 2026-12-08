package db

import (
	"errors"
	"slices"
	"testing"
)

// find returns the kind of one object, and whether it is there.
func find(schemas []Schema, schema, name string) (ObjectKind, bool) {
	for _, s := range schemas {
		if s.Name == schema {
			for _, o := range s.Objects {
				if o.Name == name {
					return o.Kind, true
				}
			}
		}
	}
	return 0, false
}

func expect(t *testing.T, got []Schema, schema string, want map[string]ObjectKind) {
	t.Helper()
	for name, kind := range want {
		if k, ok := find(got, schema, name); !ok || k != kind {
			t.Error(name, "is", k, ok, "not", kind)
		}
	}
}

func count(schemas []Schema, name string) (n int) {
	for _, s := range schemas {
		for _, o := range s.Objects {
			if o.Name == name {
				n++
			}
		}
	}
	return n
}

func TestPostgresBrowse(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		p := postgres(t, port)
		run(t, p, `DROP SCHEMA IF EXISTS browse CASCADE; DROP SCHEMA IF EXISTS browse_empty CASCADE;
		CREATE SCHEMA browse; CREATE SCHEMA browse_empty;
		CREATE TABLE browse."Orders" (id serial PRIMARY KEY);
		INSERT INTO browse."Orders" SELECT FROM generate_series(1, 5); ANALYZE browse."Orders";
		CREATE VIEW browse.v AS SELECT 1 AS one;
		CREATE MATERIALIZED VIEW browse.mv AS SELECT 1 AS one;
		CREATE FUNCTION browse.f(int) RETURNS int LANGUAGE sql AS 'SELECT $1';
		CREATE FUNCTION browse.f(text) RETURNS text LANGUAGE sql AS 'SELECT $1';
		CREATE PROCEDURE browse.pr() LANGUAGE sql AS 'SELECT 1';
		CREATE TYPE browse.mood AS ENUM ('ok');
		CREATE TYPE browse.pair AS (a int, b int)`)

		got, err := p.Browse(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		expect(t, got, "browse", map[string]ObjectKind{
			"Orders": TableObject, "v": ViewObject, "mv": MaterializedViewObject, "f": FunctionObject,
			"pr": ProcedureObject, "Orders_id_seq": SequenceObject, "mood": TypeObject, "pair": TypeObject,
		})
		// Overloads are one line, and a table's row type is not listed as a type.
		if count(got, "f") != 1 || count(got, "Orders") != 1 {
			t.Error("listed twice", got)
		}
		i := slices.IndexFunc(got, func(s Schema) bool { return s.Name == "browse_empty" })
		if i < 0 || len(got[i].Objects) != 0 || got[0].Name != "public" {
			t.Error("an empty schema belongs in the list, and public first", got)
		}
		for _, s := range got {
			for _, o := range s.Objects {
				if o.Name == "Orders" && o.Rows != 5 {
					t.Error("estimate", o.Rows)
				}
			}
		}
		// Naming the database connected to is the same; another is looked into
		// over its own connection.
		if same, err := p.Browse(ctx, "rowlark_test"); err != nil || count(same, "mv") != 1 {
			t.Error(same, err)
		}
		other, err := p.Browse(ctx, "postgres")
		if err != nil || count(other, "mv") != 0 {
			t.Error("browsed the wrong database", other, err)
		}
		var se *ServerError
		if _, err := p.Browse(ctx, "no_such_database"); !errors.As(err, &se) && err == nil {
			t.Error("no error for a missing database")
		}
		run(t, p, "DROP SCHEMA browse CASCADE; DROP SCHEMA browse_empty")
	}
}

func TestMySQLBrowse(t *testing.T) {
	needServers(t)
	for _, port := range myPorts {
		m := mysqlAt(t, port)
		run(t, m, `DROP TABLE IF EXISTS browse_t; DROP VIEW IF EXISTS browse_v;
		DROP FUNCTION IF EXISTS browse_f; DROP PROCEDURE IF EXISTS browse_p;
		CREATE TABLE browse_t (id int PRIMARY KEY); CREATE VIEW browse_v AS SELECT 1 AS one;
		CREATE PROCEDURE browse_p() SELECT 1`)
		kinds := map[string]ObjectKind{"browse_t": TableObject, "browse_v": ViewObject, "browse_p": ProcedureObject}
		// A function needs a right the test user lacks while binary logging is on.
		if _, _, err := tryRun(m, "CREATE FUNCTION browse_f() RETURNS int DETERMINISTIC RETURN 1"); err == nil {
			kinds["browse_f"] = FunctionObject
		}
		if m.MariaDB() {
			run(t, m, "DROP SEQUENCE IF EXISTS browse_s; CREATE SEQUENCE browse_s")
			kinds["browse_s"] = SequenceObject
		}
		dbs, err := m.Databases(ctx)
		if err != nil || !slices.Contains(dbs, "rowlark_test") || slices.Contains(dbs, "information_schema") {
			t.Fatal(dbs, err)
		}
		for _, name := range []string{"", "rowlark_test"} {
			got, err := m.Browse(ctx, name)
			if err != nil || len(got) != 1 || got[0].Name != "" {
				t.Fatal(got, err)
			}
			expect(t, got, "", kinds)
		}
		run(t, m, `DROP TABLE browse_t; DROP VIEW browse_v; DROP FUNCTION IF EXISTS browse_f; DROP PROCEDURE browse_p`)
		if m.MariaDB() {
			run(t, m, "DROP SEQUENCE browse_s")
		}
	}
}

func TestBrowseAfterClose(t *testing.T) {
	needServers(t)
	p := postgres(t, pgPorts[2])
	m := mysqlAt(t, myPorts[0])
	p.Close()
	m.Close()
	if _, err := m.Databases(ctx); err == nil {
		t.Error("databases of a closed connection")
	}
	if _, err := m.Browse(ctx, "rowlark_test"); err == nil {
		t.Error("browsed a closed connection")
	}
}
