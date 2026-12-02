package db

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParsePostgresURL(t *testing.T) {
	c, pw, err := ParsePostgresURL(" postgres://a%40b:p%3Aw@db:6543/my%20db?sslmode=verify-full&sslrootcert=/ca&sslcert=/c&sslkey=/k&application_name=R&connect_timeout=5\n")
	want := Config{Host: "db", Port: 6543, User: "a@b", Database: "my db", TLS: TLSVerifyFull,
		CACert: "/ca", ClientCert: "/c", ClientKey: "/k", Timeout: 5 * time.Second, ApplicationName: "R"}
	if err != nil || c != want || pw != "p:w" {
		t.Fatal(c, pw, err)
	}
	c, _, err = ParsePostgresURL("postgresql://bob@[::1]")
	if err != nil || c.Host != "::1" || c.Port != 5432 || c.Database != "bob" || c.TLS != TLSPrefer {
		t.Fatal(c, err)
	}
	for _, bad := range []string{
		"mysql://u@h/d", "postgres://u@/d", "postgres://h/d", "postgres://u@h/d?sslmode=allow",
		"postgres://u@h/d?sslmod=require", "postgres://u@h/d?connect_timeout=0", "postgres://u@h/d?connect_timeout=1.5",
		"postgres://u@h/d?sslmode=require&sslmode=disable", "postgres://u@h:99999/d", "postgres://u@h/d?a=%zz",
		"postgres://bad%FFname@h/d", "postgres://u@%2Fvar%2Frun/d", "postgres://u:secret@h:x/d",
	} {
		if _, _, err := ParsePostgresURL(bad); err == nil {
			t.Error("accepted", bad)
		} else if strings.Contains(err.Error(), "secret") {
			t.Error("password in error", err)
		}
	}
}

func TestMissingCertificateFiles(t *testing.T) {
	c := NewConfig("h", 1, "u", "d")
	c.CACert = "/no/such.pem"
	if _, err := postgresConfig(c, ""); err == nil || !strings.Contains(err.Error(), "CA certificate") {
		t.Fatal(err)
	}
	if _, err := mysqlConfig(c, ""); err == nil {
		t.Fatal("mysql accepted a missing file")
	}
	c.CACert = "config.go" // exists, but holds no certificate
	c.TLS = TLSVerifyFull
	if _, err := mysqlConfig(c, ""); err == nil {
		t.Fatal("accepted a non-certificate")
	}
}

func TestMySQLTLSModes(t *testing.T) {
	c := NewConfig("h", 1, "u", "d")
	for mode, skip := range map[TLSMode]bool{TLSPrefer: true, TLSRequire: true, TLSVerifyCA: true, TLSVerifyFull: false} {
		c.TLS = mode
		got, err := mysqlTLS(c)
		if err != nil || got.InsecureSkipVerify != skip {
			t.Fatal(mode, err)
		}
	}
	c.TLS = "nonsense"
	if _, err := mysqlTLS(c); err == nil {
		t.Fatal("accepted")
	}
}

func v(k Kind, s string) Value { return Value{Kind: k, Text: s} }

func TestPostgresValues(t *testing.T) {
	cases := []struct {
		typ, in string
		want    Value
	}{
		{"INT8", "9223372036854775807", v(Int, "9223372036854775807")},
		{"NUMERIC", "0.10", v(Decimal, "0.10")},
		{"BOOL", "t", v(Bool, "t")},
		{"BOOL", "maybe", v(Unknown, "maybe")},
		{"BYTEA", `\xdead`, v(Bytes, "\xde\xad")},
		{"BYTEA", `\xzz`, v(Unknown, `\xzz`)},
		{"TIMESTAMPTZ", "2026-03-29 02:30:00+01", v(Timestamp, "2026-03-29 02:30:00+01")},
		{"mood", "happy", v(Unknown, "happy")},
		{"TEXT[]", `{NULL,"NULL","a \"b\"",c}`, Value{Kind: Array, Items: []Value{{Kind: Null}, v(Text, "NULL"), v(Text, `a "b"`), v(Text, "c")}}},
		{"INT4[]", "{{1},{}}", Value{Kind: Array, Items: []Value{{Kind: Array, Items: []Value{v(Int, "1")}}, {Kind: Array, Items: []Value{}}}}},
	}
	for _, c := range cases {
		if got := pgValue(c.typ, c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s = %+v", c.typ, c.in, got)
		}
	}
	for _, bad := range []string{"[0:1]={1,2}", "{1,2", "{1,,", "1,2", "{1}x", `{"open`, `{"a"b}`, `{"a\`, "{{1}"} {
		if got := pgValue("INT4[]", bad); got.Kind != Unknown || got.Text != bad {
			t.Error(bad, got)
		}
	}
	if pgValue("BOX[]", "{(1,2),(3,4)}").Kind != Unknown || pgCell("TEXT", []byte{0xff}).Kind != Bytes || pgCell("TEXT", nil).Kind != Null {
		t.Fatal("edge cases")
	}
}

func TestMySQLValues(t *testing.T) {
	for _, c := range []struct {
		typ, in string
		kind    Kind
	}{
		{"UNSIGNED BIGINT", "18446744073709551615", Int}, {"DECIMAL", "0.10", Decimal}, {"YEAR", "0000", Unknown},
		{"BLOB", "plain", Text}, {"BLOB", "\x00\x01", Bytes}, {"BIT", "A", Bytes}, {"VARCHAR", "\xff", Bytes},
		{"DATETIME", "0000-00-00 00:00:00", Timestamp}, {"DATE", "0000-00-00", Date}, {"TIME", "-838:59:59", Time},
		{"JSON", "{}", JSON}, {"DOUBLE", "1.5", Float}, {"ENUM", "a", Text},
	} {
		if got := mysqlValue(c.typ, []byte(c.in)); got.Kind != c.kind || got.Text != c.in {
			t.Error(c.typ, c.in, got)
		}
	}
	if got := mysqlValue("YEAR", []byte("0")); got.Text != "0000" {
		t.Fatal(got)
	}
	if mysqlValue("INT", nil).Kind != Null {
		t.Fatal("null")
	}
}
