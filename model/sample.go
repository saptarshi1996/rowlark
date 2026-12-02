package model

import "fmt"

type Database struct {
	Name   string
	Tables []string
}

type Connection struct {
	Name, Engine, Version string
	Databases             []Database
}

func (c Connection) Dialect() Dialect {
	if c.Engine == "PostgreSQL" {
		return Postgres
	}
	return MySQL
}

// SampleConnections is made-up data standing in for saved connections.
func SampleConnections() []Connection {
	shop := []string{"orders", "invoices", "refunds"}
	return []Connection{
		{"local-postgres", "PostgreSQL", "PG 16", []Database{{"rowlark_test", []string{"users", "orders", "order_items", "products", "payments"}}, {"analytics_dw", []string{"events"}}}},
		{"local-mysql8", "MySQL", "MySQL 8", []Database{{"rowlark_test", []string{"users", "orders"}}}},
		{"local-mariadb", "MariaDB", "MariaDB 11", []Database{{"rowlark_test", []string{"users", "orders"}}}},
		{"shop-production", "PostgreSQL", "PG 15", []Database{{"shop", shop}}},
	}
}

// SampleTable makes the same rows every time for a given table name.
func SampleTable(name string) *Table {
	t := &Table{Name: name, Columns: []Column{
		{"id", "bigint", false}, {"email", "text", false}, {"name", "text", true},
		{"plan", "text", false}, {"balance", "numeric(12,2)", false}, {"created_at", "timestamptz", false},
	}}
	people := []string{"Amara Okafor", "Li Wei", "Sofia Rossi", "Jakub Kowalski", "Noor Haddad", "Mateo Silva", "Priya Nair", "Emil Berg"}
	plans := []string{"team", "pro", "free", "pro", "enterprise"}
	for i := range 200 {
		r := &Row{Values: []Value{
			Text(fmt.Sprint(10482 - i)),
			Text(fmt.Sprintf("user%d@example.com", 10482-i)),
			Text(people[i%len(people)]),
			Text(plans[i%len(plans)]),
			Text(fmt.Sprintf("%d.%02d", (i*379)%5000, (i*7)%100)),
			Text(fmt.Sprintf("2026-11-%02d %02d:%02d:00+00", 28-i%28, i%24, i%60)),
		}}
		if i%11 == 5 {
			r.Values[2] = Null
		}
		t.Rows = append(t.Rows, r)
	}
	return t
}
