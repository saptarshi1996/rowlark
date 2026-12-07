package model

import (
	"slices"
	"strings"
	"testing"
)

func fixture() *Table {
	return &Table{Name: "t", Columns: []Column{{"id", "bigint", false}, {"name", "text", true}, {"amt", "numeric(30,2)", false}, {"ok", "boolean", false}},
		Rows: []*Row{
			{Values: []Value{Text("9007199254740993"), Text("a"), Text("1.50"), Text("true")}},
			{Values: []Value{Text("9007199254740992"), Null, Text("10.00"), Text("false")}},
		}}
}

func TestStagingAndSQL(t *testing.T) {
	tb := fixture()
	a, b := tb.Rows[0], tb.Rows[1]
	tb.Set(a, 1, Text(`o'k\`))
	tb.Set(a, 2, Text("2.00"))
	tb.Set(a, 2, Text("1.50")) // back to original
	tb.ToggleDelete(b)
	n := tb.AddRow()
	if got := tb.Pending(); got != 3 {
		t.Fatalf("pending = %d", got)
	}
	want := []string{
		"UPDATE \"t\" SET \"name\" = 'o''k\\'\nWHERE \"id\" = '9007199254740993'::bigint;",
		`DELETE FROM "t" WHERE "id" = '9007199254740992'::bigint;`,
		`INSERT INTO "t" DEFAULT VALUES;`,
	}
	if got := tb.Statements(Postgres); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	my := strings.Join(tb.Statements(MySQL), "\n")
	for _, s := range []string{`'o''k\\'`, "CAST('9007199254740993' AS SIGNED)", "INSERT INTO `t` () VALUES ();"} {
		if !strings.Contains(my, s) {
			t.Fatalf("missing %s in %s", s, my)
		}
	}
	tb.Set(n, 1, Null)
	tb.Set(n, 2, Text("3"))
	tb.Set(n, 3, Text("true"))
	if got := tb.Insert(n, MySQL); got != "INSERT INTO `t` (`name`, `amt`, `ok`)\nVALUES (NULL, CAST('3' AS DECIMAL(30,2)), TRUE);" {
		t.Fatal(got)
	}
	tb.Apply()
	if tb.Pending() != 0 || len(tb.Rows) != 2 || n.Values[0].Text != "9007199254740994" {
		t.Fatalf("apply: %+v", n)
	}
}

func TestLiteralOtherTypes(t *testing.T) {
	for _, c := range []struct{ v, typ, want string }{
		{"false", "boolean", "FALSE"}, {"maybe", "boolean", "'maybe'"},
		{"2026-01-01", "timestamptz", "CAST('2026-01-01' AS DATETIME)"}, {"2026-01-01", "date", "'2026-01-01'"},
	} {
		if got := literal(Text(c.v), c.typ, MySQL); got != c.want {
			t.Fatal(got)
		}
	}
}

func TestDuplicateDiscard(t *testing.T) {
	tb := fixture()
	d := tb.Duplicate(tb.Rows[0])
	if !d.Values[0].Default || d.Values[1].Text != "a" || d.Values[0].String() != "DEFAULT" || Null.String() != "NULL" {
		t.Fatal("duplicate")
	}
	tb.ToggleDelete(d)
	tb.AddRow()
	tb.Set(tb.Rows[0], 1, Text("z"))
	tb.Discard()
	if tb.Pending() != 0 || len(tb.Rows) != 2 {
		t.Fatal("discard")
	}
}

func TestView(t *testing.T) {
	tb := fixture()
	rows, err := tb.View("amt > 2 AND ok = 'false'", -1, false)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	// Exact comparison: these differ only beyond float64 precision.
	rows, _ = tb.View("", 0, false)
	if tb.Rows[rows[0]].Values[0].Text != "9007199254740992" {
		t.Fatal("sort")
	}
	rows, _ = tb.View("", 0, true)
	if tb.Rows[rows[0]].Values[0].Text != "9007199254740993" {
		t.Fatal("sort desc")
	}
	for _, bad := range []string{"nope = 1", "garbage"} {
		if _, err := tb.View(bad, -1, false); err == nil {
			t.Fatal(bad)
		}
	}
	if compare("a", "b") >= 0 {
		t.Fatal("text compare")
	}
	// Smallest first. Pairs that round to the same float still order exactly.
	for _, pair := range [][2]string{
		{"-2", "1"}, {"9", "10"}, {"1.50", "2"}, {"0.1", "0.10000000000000000001"},
		{"9007199254740992", "9007199254740993"}, {"2026-11-01", "2026-11-02"}, {"1x", "2"}, {"", "0"}, {"NaN", "a"},
	} {
		if compare(pair[0], pair[1]) >= 0 || compare(pair[1], pair[0]) <= 0 {
			t.Error("out of order", pair)
		}
	}
	if compare("1.0", "1.00") != 0 {
		t.Error("equal numbers written differently")
	}
}

func TestParseSampleAndDestructive(t *testing.T) {
	for _, q := range []string{"select *\nfrom users limit 5;", "SELECT * FROM public.users LIMIT 5;"} {
		if n, l, ok := ParseSample(q); !ok || n != "users" || l != 5 {
			t.Fatal(q, n, l, ok)
		}
	}
	for _, bad := range []string{"select 1", "select * from u limit 99999999999999999999"} {
		if _, _, ok := ParseSample(bad); ok {
			t.Fatal(bad)
		}
	}
	for q, want := range map[string]bool{
		"drop table x": true, "TRUNCATE x": true, "delete from x": true, "update x set a=1": true,
		"-- where\ndelete from x": true, "select 1; delete from x": true,
		"delete from x where id=1": false, "update x set a=1 where b": false, "select 1;": false,
	} {
		if (Destructive(q) != "") != want {
			t.Fatal(q)
		}
	}
}

func TestSamples(t *testing.T) {
	cs := SampleConnections()
	if cs[0].Dialect() != Postgres || cs[1].Dialect() != MySQL {
		t.Fatal("dialect")
	}
	if len(SampleTable("users").Rows) != 200 {
		t.Fatal("rows")
	}
}

func TestSampleCatalog(t *testing.T) {
	users := SampleTable("users")
	for _, kind := range []Kind{Tables, Views, MaterializedViews} {
		if !kind.HasRows() {
			t.Fatal(kind)
		}
		for _, part := range Parts(kind) {
			s := SampleStructure(users, part)
			if len(s.Columns) == 0 || len(s.Rows) == 0 || len(s.Rows[0].Values) != len(s.Columns) {
				t.Fatal(kind, part)
			}
		}
	}
	if len(Parts(Tables)) != 5 || len(Parts(MaterializedViews)) != 2 || len(Parts(Views)) != 1 {
		t.Fatal("parts")
	}
	columns := SampleStructure(users, "Columns")
	if columns.Rows[2].Values[2].Text != "yes" || columns.Rows[1].Values[3].Text != "unique" {
		t.Fatal("columns")
	}
	for _, kind := range []Kind{Views, MaterializedViews, Functions, Procedures} {
		if !strings.Contains(SampleSource(kind, "public", "x"), "public.x") {
			t.Fatal(kind)
		}
	}
	if !strings.Contains(SampleSource(Functions, "", "touch_updated_at"), "RETURNS trigger") {
		t.Fatal("trigger function")
	}
	for _, kind := range []Kind{Sequences, Types} {
		if kind.HasRows() || SampleSource(kind, "public", "x") != "" || len(SampleProperties(kind).Rows) == 0 {
			t.Fatal(kind)
		}
	}
}

func TestQualified(t *testing.T) {
	for _, c := range []struct {
		schema, name string
		d            Dialect
		want         string
	}{
		{"public", "users", Postgres, "public.users"},
		{"", "users", MySQL, "users"},
		{"public", `Odd "name"; drop`, Postgres, `public."Odd ""name""; drop"`},
		{"", "a`b", MySQL, "`a``b`"},
	} {
		if got := Qualified(c.schema, c.name, c.d); got != c.want {
			t.Fatal(got)
		}
	}
}

func TestServer(t *testing.T) {
	c := Connection{Engine: "MariaDB"}
	if c.Server() != "MariaDB" {
		t.Fatal(c.Server())
	}
	c.Version = "10.11"
	if c.Server() != "MariaDB 10.11" {
		t.Fatal(c.Server())
	}
}
