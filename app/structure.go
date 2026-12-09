package app

// Structure and Source of an object on a server, read from its catalogs.

import (
	"context"
	"errors"
	"slices"
	"unicode/utf8"

	"rowlark/db"
	"rowlark/model"
)

// driver is the live connection of a reference, or why there is none.
func (s *Service) driver(r Ref) (db.Driver, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.live[r.Conn]; d != nil {
		return d, nil
	}
	return nil, errNotConnected
}

func objectRef(r Ref) db.ObjectRef {
	return db.ObjectRef{Database: r.DB, Schema: r.Schema, Name: r.Name, Kind: db.ObjectKind(slices.Index(folderKinds, model.Kind(r.Kind)))}
}

// textPage is a section as a page of text. Nothing in it can be edited.
func textPage(t db.Section) Page {
	p := Page{Columns: []Column{}, Rows: []Row{}, Matched: len(t.Rows), Total: len(t.Rows)}
	for i, name := range t.Head {
		chars := utf8.RuneCountInString(name)
		for _, r := range t.Rows[:min(len(t.Rows), sampled)] {
			chars = max(chars, utf8.RuneCountInString(cut(r[i])))
		}
		p.Columns = append(p.Columns, Column{Name: name, Chars: chars})
	}
	for id, r := range t.Rows {
		row := Row{ID: id, Cells: []Cell{}}
		for _, text := range r {
			row.Cells = append(row.Cells, Cell{Text: cut(text)})
		}
		p.Rows = append(p.Rows, row)
	}
	return p
}

func (s *Service) serverStructure(ctx context.Context, r Ref, part string) Page {
	d, err := s.driver(r)
	if err != nil {
		return problem(err)
	}
	t, err := d.Structure(ctx, objectRef(r), part)
	if err != nil {
		return problem(err)
	}
	return textPage(t)
}

func (s *Service) serverSource(ctx context.Context, r Ref) Source {
	fail := func(err error) Source { return Source{Properties: problem(err)} }
	d, err := s.driver(r)
	if err != nil {
		return fail(err)
	}
	def, err := d.Definition(ctx, objectRef(r))
	if err != nil {
		return fail(err)
	}
	switch {
	case def.SQL != "":
		return Source{Text: def.SQL, Properties: noRows()}
	case len(def.Properties.Head) > 0:
		return Source{Properties: textPage(def.Properties)}
	}
	return fail(errors.New("the server has no definition to show for this"))
}
