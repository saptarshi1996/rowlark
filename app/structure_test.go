package app

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"rowlark/db"
)

func TestStructureFromAServer(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	p := s.Structure(ctx, events, "Columns")
	if p.Problem != "" || len(p.Columns) != 2 || p.Columns[0].Name != "Column" || len(p.Rows) != 2 || p.Matched != 2 {
		t.Fatalf("%+v", p)
	}
	if want := (db.ObjectRef{Database: "shop", Schema: "billing", Name: "events", Kind: db.TableObject}); d.objects[0] != want {
		t.Errorf("%+v", d.objects[0])
	}
	// Long text is cut for the grid, and the column is sized by what is shown.
	if got := p.Rows[1].Cells[1].Text; got != strings.Repeat("é", maxCell)+"…" || p.Columns[1].Chars != maxCell+1 {
		t.Error(len(got), p.Columns[1].Chars)
	}
	// A section the table has none of is empty, not a problem.
	if p := s.Structure(ctx, events, "Triggers"); p.Problem != "" || len(p.Rows) != 0 || len(p.Columns) != 2 {
		t.Errorf("%+v", p)
	}
	view := events
	view.Kind = "Views"
	s.Structure(ctx, view, "Columns")
	if d.objects[len(d.objects)-1].Kind != db.ViewObject {
		t.Error("the kind of object")
	}
	noNil(t, "structure", reflect.ValueOf(p))

	d.fail = map[string]error{"structure": &db.ServerError{Code: "42P01", Message: `relation "x" does not exist`}}
	if p := s.Structure(ctx, events, "Columns"); p.Problem != `relation "x" does not exist` || len(p.Columns) != 0 {
		t.Errorf("%+v", p)
	}
	delete(s.live, "shop")
	if p := s.Structure(ctx, events, "Columns"); !strings.HasPrefix(p.Problem, "Not connected") {
		t.Errorf("%+v", p)
	}
}

func TestSourceFromAServer(t *testing.T) {
	s, d := opened(t, "PostgreSQL", nil)
	view := events
	view.Kind = "Views"
	if src := s.Source(ctx, view); src.Text != "CREATE VIEW v AS SELECT 1" || src.Properties.Problem != "" || len(src.Properties.Rows) != 0 {
		t.Errorf("%+v", src)
	}
	seq := events
	seq.Kind = "Sequences"
	if src := s.Source(ctx, seq); src.Text != "" || len(src.Properties.Rows) != 1 || src.Properties.Rows[0].Cells[1].Text != "5" {
		t.Errorf("%+v", src)
	}
	fn := events
	fn.Kind = "Functions"
	if src := s.Source(ctx, fn); src.Text != "" || src.Properties.Problem == "" {
		t.Errorf("nothing to show: %+v", src)
	}
	d.fail = map[string]error{"definition": errors.New("permission denied")}
	if src := s.Source(ctx, view); src.Properties.Problem != "permission denied" || src.Text != "" {
		t.Errorf("%+v", src)
	}
	delete(s.live, "shop")
	if src := s.Source(ctx, view); !strings.HasPrefix(src.Properties.Problem, "Not connected") {
		t.Errorf("%+v", src)
	}
}
