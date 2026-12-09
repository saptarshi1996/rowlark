package db

import (
	"fmt"
	"strings"
	"testing"
)

// shown is a section's rows, written out so a failure can be read.
func shown(t *testing.T, d Driver, o ObjectRef, part string) string {
	t.Helper()
	s, err := d.Structure(ctx, o, part)
	if err != nil {
		t.Fatal(part, err)
	}
	if s.Rows == nil {
		t.Fatal(part, "has no rows slice")
	}
	return fmt.Sprintf("%q", s.Rows)
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

func TestPostgresStructure(t *testing.T) {
	needServers(t)
	for _, port := range pgPorts {
		p := postgres(t, port)
		run(t, p, `DROP VIEW IF EXISTS st_view; DROP MATERIALIZED VIEW IF EXISTS st_matview; DROP TABLE IF EXISTS st_child; DROP TABLE IF EXISTS st_parent;
		DROP FUNCTION IF EXISTS st_touch() CASCADE; DROP FUNCTION IF EXISTS st_add(int); DROP FUNCTION IF EXISTS st_add(text);
		DROP TYPE IF EXISTS st_mood; DROP DOMAIN IF EXISTS st_nat; DROP SEQUENCE IF EXISTS st_seq;
		CREATE TABLE st_parent (id bigserial PRIMARY KEY, code text UNIQUE NOT NULL, amount numeric(12,2) DEFAULT 0 CONSTRAINT st_amount CHECK (amount >= 0), note text);
		CREATE TABLE st_child (id int PRIMARY KEY, parent bigint REFERENCES st_parent(id) ON DELETE CASCADE, label text);
		CREATE INDEX st_child_label_idx ON st_child (lower(label));
		CREATE FUNCTION st_touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
		CREATE TRIGGER st_child_touch BEFORE UPDATE OR INSERT ON st_child FOR EACH ROW EXECUTE FUNCTION st_touch();
		CREATE FUNCTION st_add(a int) RETURNS int LANGUAGE sql AS 'SELECT a + 1';
		CREATE FUNCTION st_add(a text) RETURNS text LANGUAGE sql AS 'SELECT a || ''1''';
		CREATE VIEW st_view AS SELECT id, code FROM st_parent;
		CREATE MATERIALIZED VIEW st_matview AS SELECT id FROM st_parent;
		CREATE TYPE st_mood AS ENUM ('sad', 'ok', 'happy'); CREATE DOMAIN st_nat AS int CHECK (VALUE > 0);
		CREATE SEQUENCE st_seq START 5 INCREMENT 2`)
		parent, child := ObjectRef{Schema: "public", Name: "st_parent"}, ObjectRef{Schema: "public", Name: "st_child"}

		same(t, "columns", shown(t, p, parent, "Columns"), `[["id" "bigint" "no" "nextval('st_parent_id_seq'::regclass)" "primary"] ["code" "text" "no" "" "unique"] ["amount" "numeric(12,2)" "yes" "0" ""] ["note" "text" "yes" "" ""]]`)
		same(t, "indexes", shown(t, p, parent, "Indexes"), `[["st_parent_pkey" "id" "btree" "yes"] ["st_parent_code_key" "code" "btree" "yes"]]`)
		same(t, "constraints", shown(t, p, parent, "Constraints"), `[["st_parent_pkey" "primary key" "PRIMARY KEY (id)"] ["st_amount" "check" "CHECK (amount >= 0::numeric)"] ["st_parent_code_key" "unique" "UNIQUE (code)"]]`)
		same(t, "no foreign keys", shown(t, p, parent, "Foreign keys"), `[]`)
		same(t, "no triggers", shown(t, p, parent, "Triggers"), `[]`)
		same(t, "indexes on an expression", shown(t, p, child, "Indexes"), `[["st_child_pkey" "id" "btree" "yes"] ["st_child_label_idx" "lower(label)" "btree" "no"]]`)
		same(t, "foreign keys", shown(t, p, child, "Foreign keys"), `[["st_child_parent_fkey" "parent" "st_parent (id)" "CASCADE"]]`)
		same(t, "triggers", shown(t, p, child, "Triggers"), `[["st_child_touch" "before" "insert, update" "st_touch()"]]`)
		same(t, "a materialized view's columns", shown(t, p, ObjectRef{Schema: "public", Name: "st_matview"}, "Columns"), `[["id" "bigint" "yes" "" ""]]`)

		if _, err := p.Structure(ctx, parent, "Nope"); err == nil {
			t.Error("a section that does not exist")
		}
		if _, err := p.Structure(ctx, ObjectRef{Schema: "public", Name: "missing"}, "Columns"); err == nil {
			t.Error("a table that does not exist")
		}

		def := func(name string, kind ObjectKind) Definition {
			t.Helper()
			d, err := p.Definition(ctx, ObjectRef{Schema: "public", Name: name, Kind: kind})
			if err != nil {
				t.Fatal(name, err)
			}
			return d
		}
		if d := def("st_view", ViewObject); !strings.HasPrefix(d.SQL, `CREATE VIEW "public"."st_view" AS`) || !strings.Contains(d.SQL, "st_parent") {
			t.Error("view", d.SQL)
		}
		if d := def("st_matview", MaterializedViewObject); !strings.HasPrefix(d.SQL, `CREATE MATERIALIZED VIEW "public"."st_matview" AS`) {
			t.Error("materialized view", d.SQL)
		}
		if d := def("st_touch", FunctionObject); !strings.HasPrefix(d.SQL, "CREATE OR REPLACE FUNCTION public.st_touch()") {
			t.Error("function", d.SQL)
		}
		// Each overload has its own definition.
		if d := def("st_add", FunctionObject); strings.Count(d.SQL, "CREATE OR REPLACE FUNCTION public.st_add(") != 2 || !strings.Contains(d.SQL, "\n\nCREATE") {
			t.Error("overloads", d.SQL)
		}
		same(t, "sequence", fmt.Sprintf("%q", def("st_seq", SequenceObject).Properties.Rows),
			`[["Type" "bigint"] ["Start" "5"] ["Increment" "2"] ["Minimum" "1"] ["Maximum" "9223372036854775807"] ["Cycles" "no"] ["Last value" ""]]`)
		same(t, "enum", fmt.Sprintf("%q", def("st_mood", TypeObject).Properties.Rows), `[["sad"] ["ok"] ["happy"]]`)
		same(t, "domain", fmt.Sprintf("%q", def("st_nat", TypeObject).Properties.Rows), `[["Kind" "domain"] ["Base type" "integer"]]`)
		if d := def("st_parent", TableObject); d.SQL != "" || len(d.Properties.Rows) != 0 {
			t.Error("a table has no source", d)
		}
		for _, o := range []ObjectRef{{Name: "missing", Kind: ViewObject}, {Name: "missing", Kind: SequenceObject}, {Name: "missing", Kind: TypeObject}} {
			o.Schema = "public"
			if _, err := p.Definition(ctx, o); err == nil {
				t.Error("missing", o)
			}
		}
	}
}

func TestMySQLStructure(t *testing.T) {
	needServers(t)
	for _, port := range myPorts {
		m := mysqlAt(t, port)
		// MariaDB writes some of what it knows differently. It is shown as the server says it.
		maria := port == 33106
		run(t, m, `DROP VIEW IF EXISTS st_view; DROP TABLE IF EXISTS st_child; DROP TABLE IF EXISTS st_parent;
		CREATE TABLE st_parent (id bigint AUTO_INCREMENT PRIMARY KEY, code varchar(20) NOT NULL UNIQUE, amount decimal(12,2) DEFAULT 0, note text, CONSTRAINT st_amount CHECK (amount >= 0));
		CREATE TABLE st_child (id int PRIMARY KEY, parent bigint, label varchar(10) DEFAULT 'x', FOREIGN KEY (parent) REFERENCES st_parent(id) ON DELETE CASCADE, INDEX st_child_label_idx (label));
		CREATE VIEW st_view AS SELECT id, code FROM st_parent`)
		parent, child := ObjectRef{Database: "rowlark_test", Name: "st_parent"}, ObjectRef{Database: "rowlark_test", Name: "st_child"}

		if maria {
			same(t, "columns", shown(t, m, parent, "Columns"), `[["id" "bigint(20)" "no" "auto_increment" "primary"] ["code" "varchar(20)" "no" "" "unique"] ["amount" "decimal(12,2)" "yes" "0.00" ""] ["note" "text" "yes" "NULL" ""]]`)
			same(t, "constraints", shown(t, m, parent, "Constraints"), "[[\"PRIMARY\" \"primary key\" \"PRIMARY KEY (id)\"] [\"st_amount\" \"check\" \"CHECK (`amount` >= 0)\"] [\"code\" \"unique\" \"UNIQUE (code)\"]]")
			same(t, "other columns", shown(t, m, child, "Columns"), `[["id" "int(11)" "no" "" "primary"] ["parent" "bigint(20)" "yes" "NULL" ""] ["label" "varchar(10)" "yes" "'x'" ""]]`)
		} else {
			same(t, "columns", shown(t, m, parent, "Columns"), `[["id" "bigint" "no" "auto_increment" "primary"] ["code" "varchar(20)" "no" "" "unique"] ["amount" "decimal(12,2)" "yes" "0.00" ""] ["note" "text" "yes" "" ""]]`)
			same(t, "constraints", shown(t, m, parent, "Constraints"), "[[\"PRIMARY\" \"primary key\" \"PRIMARY KEY (id)\"] [\"st_amount\" \"check\" \"CHECK ((`amount` >= 0))\"] [\"code\" \"unique\" \"UNIQUE (code)\"]]")
			same(t, "other columns", shown(t, m, child, "Columns"), `[["id" "int" "no" "" "primary"] ["parent" "bigint" "yes" "" ""] ["label" "varchar(10)" "yes" "x" ""]]`)
		}
		same(t, "indexes", shown(t, m, parent, "Indexes"), `[["PRIMARY" "id" "BTREE" "yes"] ["code" "code" "BTREE" "yes"]]`)
		same(t, "no foreign keys", shown(t, m, parent, "Foreign keys"), `[]`)
		same(t, "no triggers", shown(t, m, parent, "Triggers"), `[]`)
		same(t, "indexes made for a key", shown(t, m, child, "Indexes"), `[["PRIMARY" "id" "BTREE" "yes"] ["parent" "parent" "BTREE" "no"] ["st_child_label_idx" "label" "BTREE" "no"]]`)
		same(t, "foreign keys", shown(t, m, child, "Foreign keys"), `[["st_child_ibfk_1" "parent" "st_parent (id)" "CASCADE"]]`)

		if _, err := m.Structure(ctx, parent, "Nope"); err == nil {
			t.Error("a section that does not exist")
		}
		d, err := m.Definition(ctx, ObjectRef{Database: "rowlark_test", Name: "st_view", Kind: ViewObject})
		if err != nil || !strings.Contains(d.SQL, "VIEW `st_view` AS select") {
			t.Error("view", d.SQL, err)
		}
		// Without a database name the connected one is used.
		d, err = m.Definition(ctx, ObjectRef{Name: "st_view", Kind: ViewObject})
		if err != nil || d.SQL == "" {
			t.Error("view in the connected database", d.SQL, err)
		}
		if maria {
			run(t, m, "DROP SEQUENCE IF EXISTS st_seq; CREATE SEQUENCE st_seq START WITH 5 INCREMENT BY 2")
			if d, err := m.Definition(ctx, ObjectRef{Database: "rowlark_test", Name: "st_seq", Kind: SequenceObject}); err != nil || !strings.Contains(d.SQL, "CREATE SEQUENCE `st_seq`") {
				t.Error("sequence", d.SQL, err)
			}
		}
		for _, k := range []ObjectKind{TableObject, TypeObject} {
			if d, err := m.Definition(ctx, ObjectRef{Database: "rowlark_test", Name: "st_parent", Kind: k}); err != nil || d.SQL != "" {
				t.Error("nothing to show", k, d, err)
			}
		}
		for _, k := range []ObjectKind{ViewObject, FunctionObject, ProcedureObject, SequenceObject} {
			if _, err := m.Definition(ctx, ObjectRef{Database: "rowlark_test", Name: "missing", Kind: k}); err == nil {
				t.Error("missing", k)
			}
		}
	}
}
