package model

import (
	"fmt"
	"strings"
	"time"
)

// Kind is a folder of objects in the sidebar.
type Kind string

const (
	Tables            Kind = "Tables"
	Views             Kind = "Views"
	MaterializedViews Kind = "Materialized views"
	Functions         Kind = "Functions"
	Procedures        Kind = "Procedures"
	Sequences         Kind = "Sequences"
	Types             Kind = "Types"
)

// HasRows says whether objects of this kind can be browsed as a table.
func (k Kind) HasRows() bool { return k == Tables || k == Views || k == MaterializedViews }

type Object struct {
	Name     string
	Estimate string // approximate row count, empty if unknown
}

type Folder struct {
	Kind    Kind
	Objects []Object
}

// Schema is a namespace. MySQL has none, so its one schema has an empty name.
type Schema struct {
	Name    string
	Folders []Folder
}

type Database struct {
	Name    string
	Schemas []Schema
}

type Connection struct {
	Name, Engine, Address string
	Databases             []Database
	Version               string // what the server said at the last connect
	TLS                   string // the chosen mode, empty to follow the host
	LastUsed              time.Time
}

// Server describes what is at the other end, as far as it is known.
func (c Connection) Server() string {
	if c.Version == "" {
		return c.Engine
	}
	return c.Engine + " " + c.Version
}

func (c Connection) Dialect() Dialect {
	if c.Engine == "PostgreSQL" {
		return Postgres
	}
	return MySQL
}

func objects(kind Kind, names ...string) Folder {
	f := Folder{Kind: kind}
	for _, n := range names {
		name, estimate, _ := strings.Cut(n, ":")
		f.Objects = append(f.Objects, Object{name, estimate})
	}
	return f
}

// SampleConnections is made-up data standing in for saved connections.
func SampleConnections() []Connection {
	shop := objects(Tables, "users:200", "orders:48k", "order_items:131k", "products:312", "payments:47k",
		// Deliberately long, like the connection further down.
		"customer_subscription_billing_adjustment_audit_log_archive_2026:1.2M")
	postgres := []Database{
		{"rowlark_test", []Schema{
			{"public", []Folder{shop,
				objects(Views, "active_users", "order_totals"),
				objects(MaterializedViews, "monthly_revenue"),
				objects(Functions, "order_total", "touch_updated_at"),
				objects(Procedures, "archive_orders"),
				objects(Sequences, "users_id_seq"),
				objects(Types, "order_status"),
			}},
			{"billing", []Folder{objects(Tables, "invoices:9k", "refunds:120")}},
		}},
		{"analytics_dw", []Schema{{"public", []Folder{objects(Tables, "events:880k", "sessions_daily:730")}}}},
		{"postgres", []Schema{{Name: "public"}}},
	}
	mysql := []Database{{"rowlark_test", []Schema{{"", []Folder{objects(Tables, "users:200", "orders:48k")}}}}}
	shopOnly := []Database{{"shop", []Schema{{"public", []Folder{objects(Tables, "orders:48k", "invoices:9k", "refunds:120")}}}}}
	// ago is zero for a connection that was never used.
	ago := func(d time.Duration) time.Time {
		if d == 0 {
			return time.Time{}
		}
		return time.Now().Add(-d)
	}
	conn := func(name, engine, address, version string, used time.Duration, databases []Database) Connection {
		return Connection{Name: name, Engine: engine, Address: address, Databases: databases, Version: version, LastUsed: ago(used)}
	}
	const day = 24 * time.Hour
	return []Connection{
		conn("local-postgres", "PostgreSQL", "rowlark@127.0.0.1:5432", "16.4", 2*time.Minute, postgres),
		conn("local-mysql8", "MySQL", "root@127.0.0.1:33080", "8.4", 8*day, mysql),
		conn("local-mariadb", "MariaDB", "rowlark@127.0.0.1:33106", "", 0, mysql),
		conn("shop-production", "PostgreSQL", "app@db.example.com:5432", "15.8", day, shopOnly),
		// Deliberately long, so that cut-off names are seen while working on the UI.
		conn("acme-corporation-eu-central-1-production-read-replica-for-finance-reporting", "PostgreSQL",
			"reporting_readonly_service_account@acme-prod-eu-central-1-replica-03.cluster-cx9d8f7a6b5c.eu-central-1.rds.amazonaws.com:5432",
			"16.4", time.Hour, shopOnly),
		conn("reporting-mysql", "MySQL", "report@reports.example.com:3306", "8.0", 0, mysql),
		conn("billing-mariadb", "MariaDB", "billing@billing.example.com:3306", "10.11", 0, mysql),
		conn("analytics-warehouse", "PostgreSQL", "analyst@warehouse.example.com:5432", "17.2", 0, postgres),
		conn("local-postgres14", "PostgreSQL", "rowlark@127.0.0.1:54314", "14.15", 0, postgres),
		conn("local-mysql9", "MySQL", "root@127.0.0.1:33090", "9.1", 0, mysql),
		conn("inventory", "PostgreSQL", "app@inventory.example.com:5432", "16.6", 0, shopOnly),
		conn("legacy-crm", "MySQL", "crm@crm.example.com:3306", "5.7", 0, mysql),
	}
}

// LargeTable is the sample table big enough to try the grid on: the tree has
// always said it holds 1.2M rows.
const LargeTable = "customer_subscription_billing_adjustment_audit_log_archive_2026"

// SampleTable makes the same rows every time for a given table name.
func SampleTable(name string) *Table {
	t := &Table{Name: name, Columns: []Column{
		{"id", "bigint", false}, {"email", "text", false}, {"name", "text", true},
		{"plan", "text", false}, {"balance", "numeric(12,2)", false}, {"created_at", "timestamptz", false},
		{"is_active", "boolean", false},
	}}
	people := []string{"Amara Okafor", "Li Wei", "Sofia Rossi", "Jakub Kowalski", "Noor Haddad", "Mateo Silva", "Priya Nair", "Emil Berg"}
	plans := []string{"team", "pro", "free", "pro", "enterprise"}
	rows := 200
	if name == LargeTable {
		rows = 1_200_000
	}
	t.Rows = make([]*Row, 0, rows)
	for i := range rows {
		person := people[i%len(people)]
		email := strings.ReplaceAll(strings.ToLower(person), " ", ".")
		if i >= len(people) {
			email += fmt.Sprint(i)
		}
		r := &Row{Values: []Value{
			Text(fmt.Sprint(rows + 10282 - i)), // counts down, and stays positive
			Text(email + "@example.com"),
			Text(person),
			Text(plans[i%len(plans)]),
			Text(fmt.Sprintf("%d.%02d", (i*379)%5000, (i*7)%100)),
			Text(fmt.Sprintf("2026-11-%02d %02d:%02d:00+00", 28-i%28, i%24, i%60)),
			Text(fmt.Sprint(i%7 != 5)),
		}}
		if i%11 == 5 {
			r.Values[1], r.Values[2] = Text(fmt.Sprintf("dev%d@example.com", i)), Null
		}
		t.Rows = append(t.Rows, r)
	}
	return t
}

// textTable makes a read-only table of plain text, for the structure screens.
func textTable(header []string, rows ...[]string) *Table {
	t := &Table{}
	for _, h := range header {
		t.Columns = append(t.Columns, Column{Name: h, Type: "text"})
	}
	for _, values := range rows {
		r := &Row{}
		for _, v := range values {
			r.Values = append(r.Values, Text(v))
		}
		t.Rows = append(t.Rows, r)
	}
	return t
}

// Parts are the sections of an object's Structure screen.
func Parts(k Kind) []string {
	switch k {
	case Tables:
		return []string{"Columns", "Indexes", "Constraints", "Foreign keys", "Triggers"}
	case MaterializedViews:
		return []string{"Columns", "Indexes"}
	}
	return []string{"Columns"}
}

// SampleStructure is one section of the Structure screen. Every sample table
// has the same one.
func SampleStructure(t *Table, part string) *Table {
	switch part {
	case "Indexes":
		return textTable([]string{"Name", "Columns", "Method", "Unique"},
			[]string{t.Name + "_pkey", "id", "btree", "yes"},
			[]string{t.Name + "_email_key", "email", "btree", "yes"},
			[]string{t.Name + "_created_at_idx", "created_at", "btree", "no"})
	case "Constraints":
		return textTable([]string{"Name", "Type", "Definition"},
			[]string{t.Name + "_pkey", "primary key", "PRIMARY KEY (id)"},
			[]string{t.Name + "_email_key", "unique", "UNIQUE (email)"},
			[]string{t.Name + "_balance_check", "check", "CHECK (balance >= 0)"})
	case "Foreign keys":
		return textTable([]string{"Name", "Columns", "References", "On delete"},
			[]string{t.Name + "_plan_fkey", "plan", "plans (code)", "RESTRICT"})
	case "Triggers":
		return textTable([]string{"Name", "When", "Event", "Function"},
			[]string{t.Name + "_touch", "before", "update", "touch_updated_at()"})
	}
	var rows [][]string
	for i, c := range t.Columns {
		null, key := "no", ""
		if c.Nullable {
			null = "yes"
		}
		switch {
		case i == 0:
			key = "primary"
		case c.Name == "email":
			key = "unique"
		}
		rows = append(rows, []string{c.Name, c.Type, null, key})
	}
	return textTable([]string{"Column", "Type", "Nullable", "Key"}, rows...)
}

// SampleProperties describes a sequence or a type, which have no source text.
func SampleProperties(k Kind) *Table {
	if k == Sequences {
		return textTable([]string{"Property", "Value"},
			[]string{"Type", "bigint"}, []string{"Start", "1"}, []string{"Increment", "1"}, []string{"Last value", "10482"})
	}
	return textTable([]string{"Value"}, []string{"new"}, []string{"paid"}, []string{"shipped"}, []string{"refunded"})
}

// SampleSource is the definition of a view, function or procedure, or "" for
// kinds that have none to show.
func SampleSource(k Kind, schema, name string) string {
	full := name
	if schema != "" {
		full = schema + "." + name
	}
	switch k {
	case Views:
		return "CREATE VIEW " + full + " AS\n SELECT id, email, name, plan\n   FROM users\n  WHERE is_active;"
	case MaterializedViews:
		return "CREATE MATERIALIZED VIEW " + full + " AS\n SELECT date_trunc('month', created_at) AS month, sum(total) AS revenue\n   FROM orders\n  GROUP BY 1;"
	case Functions:
		if name == "touch_updated_at" {
			return "CREATE OR REPLACE FUNCTION " + full + "()\n RETURNS trigger\n LANGUAGE plpgsql\nAS $function$\nBEGIN\n  NEW.updated_at := now();\n  RETURN NEW;\nEND\n$function$"
		}
		return "CREATE OR REPLACE FUNCTION " + full + "(order_id bigint)\n RETURNS numeric\n LANGUAGE sql\n STABLE\nAS $function$\n  SELECT sum(quantity * price) FROM order_items WHERE order_items.order_id = $1\n$function$"
	case Procedures:
		return "CREATE OR REPLACE PROCEDURE " + full + "(before date)\n LANGUAGE sql\nAS $procedure$\n  INSERT INTO orders_archive SELECT * FROM orders WHERE created_at < before;\n  DELETE FROM orders WHERE created_at < before;\n$procedure$"
	}
	return ""
}
