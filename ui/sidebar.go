package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// node is one visible line of the sidebar: a connection, database or table.
type node struct{ conn, db, table string }

// id is the key under which a connection or database is open or closed.
func (n node) id() string { return n.conn + "/" + n.db }

// nodes lists what the sidebar shows, given the filter and what is open.
func (s *App) nodes() []node {
	needle := strings.ToLower(strings.TrimSpace(s.filter.Text))
	var out []node
	for _, c := range s.conns {
		var inside []node
		matched := needle == ""
		for _, d := range c.Databases {
			var tables []node
			for _, t := range d.Tables {
				if strings.Contains(strings.ToLower(c.Name+" "+d.Name+" "+t), needle) {
					tables = append(tables, node{c.Name, d.Name, t})
					matched = true
				}
			}
			if needle != "" && len(tables) == 0 {
				continue
			}
			dn := node{c.Name, d.Name, ""}
			inside = append(inside, dn)
			if needle != "" || s.open[dn.id()] {
				inside = append(inside, tables...)
			}
		}
		if !matched {
			continue
		}
		cn := node{conn: c.Name}
		out = append(out, cn)
		if needle != "" || s.open[cn.id()] {
			out = append(out, inside...)
		}
	}
	return out
}

// choose opens a table, or opens and closes a connection or database.
func (s *App) choose(n node) {
	if n.table != "" {
		s.OpenTable(n.conn, n.db, n.table)
		return
	}
	s.open[n.id()] = !s.open[n.id()]
	s.tree.Refresh()
}

// nodeRow is a recycled line in the list.
type nodeRow struct {
	widget.BaseWidget
	box *fyne.Container
}

func newNodeRow() *nodeRow {
	r := &nodeRow{box: container.NewStack()}
	r.ExtendBaseWidget(r)
	return r
}

func (r *nodeRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.box) }
func (r *nodeRow) MinSize() fyne.Size                  { return fyne.NewSize(200, 28) }

func (s *App) fill(r *nodeRow, n node) {
	name, meta, indent := n.conn, s.conn(n.conn).Version, float32(8)
	var colour, bg = colText, colClear
	bold, chevron := true, true
	switch {
	case n.table != "":
		name, meta, indent, bold, chevron, colour = n.table, "", 46, false, false, colText2
		if t := s.current(); t != nil && t.conn == n.conn && t.db == n.db && t.table == n.table {
			bg, colour = colActive, colText
		}
		// Only count rows already loaded; the sidebar must not load them.
		if data := s.data[dataKey(n.conn, n.db, n.table)]; data != nil {
			meta = fmt.Sprint(len(data.Rows))
		}
	case n.db != "":
		name, indent, bold, colour = n.db, 22, false, colText2
		meta = ""
		for _, d := range s.databases(n.conn) {
			if d.Name == n.db {
				meta = fmt.Sprintf("%d tables", len(d.Tables))
				if len(d.Tables) == 1 {
					meta = "1 table"
				}
			}
		}
	}
	arrow := " "
	if chevron {
		arrow = "▸"
		if s.open[n.id()] || s.filter.Text != "" {
			arrow = "▾"
		}
	}
	lead := hbox(7, fixed(10, 18, label(arrow, 11, colMuted, false, false)), label(name, 13, colour, bold, false))
	if n.table != "" {
		lead = hbox(0, label(name, 13, colour, false, false))
	}
	back := rect(bg, colClear, 6)
	r.box.Objects = []fyne.CanvasObject{back, pad(0, 0, indent, 8,
		middle(hbox(0, lead, layout.NewSpacer(), label(meta, 11, colMuted, false, false))))}
	r.box.Refresh()
}

func (s *App) sidebar() fyne.CanvasObject {
	s.filter = widget.NewEntry()
	s.filter.SetPlaceHolder("⌕  Filter everything")
	var shown []node
	s.tree = widget.NewList(
		func() int { shown = s.nodes(); return len(shown) },
		func() fyne.CanvasObject { return newNodeRow() },
		func(i int, o fyne.CanvasObject) {
			if i < len(shown) {
				s.fill(o.(*nodeRow), shown[i])
			}
		},
	)
	s.tree.HideSeparators = true
	s.tree.OnSelected = func(i int) {
		s.tree.Unselect(i)
		if i < len(shown) {
			s.choose(shown[i])
		}
	}
	s.filter.OnChanged = func(string) { s.tree.Refresh() }
	add := newButton("+", lookPlain, s.newConnection)
	add.height, add.side = 32, 11
	s.footer = canvas.NewText("", colMuted)
	s.footer.TextSize = 12
	width := canvas.NewRectangle(colClear)
	width.SetMinSize(fyne.NewSize(268, 0))
	return container.NewStack(canvas.NewRectangle(colSide), width, container.NewBorder(
		pad(12, 10, 12, 12, container.NewBorder(nil, nil, nil, pad(0, 0, 8, 0, add), s.filter)),
		vbox(0, line(), bar(colSide, 40, s.footer)),
		nil, nil, pad(0, 4, 8, 8, s.tree)))
}
