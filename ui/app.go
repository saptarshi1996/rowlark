package ui

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"rowlark/model"
)

type view int

const (
	viewData view = iota
	viewStructure
	viewSQL
)

// tab remembers its own table, view, filter, sort and SQL text.
type tab struct {
	conn, db, table string // table is "" for a query tab
	title           string
	view            view
	where, sql      string
	sortCol         int
	sortDesc        bool
	result          *model.Table
	status          string
}

// App is the single window's state.
type App struct {
	fyne  fyne.App
	win   fyne.Window
	conns []model.Connection
	data  map[string]*model.Table
	tabs  []*tab
	cur   int
	seq   int

	tree     *widget.List
	open     map[string]bool // which connections and databases are expanded
	footer   *canvas.Text
	form     *connForm
	filter   *widget.Entry
	tabbar   *fyne.Container
	body     *fyne.Container
	message  *canvas.Text
	grid     *grid
	editor   *sqlEntry
	pending  *fyne.Container
	rowCount *canvas.Text
	lastMenu *fyne.Menu // the open right-click menu
}

// New builds the window on sample data.
func New(a fyne.App) *App {
	a.Settings().SetTheme(newTheme())
	s := &App{fyne: a, win: a.NewWindow("Rowlark"), conns: model.SampleConnections(), data: map[string]*model.Table{},
		open: map[string]bool{"local-postgres/": true, "local-postgres/rowlark_test": true}}
	s.tabbar = hbox(2)
	s.body = container.NewStack()
	s.message = canvas.NewText("Sample data: not connected to any database.", colMuted)
	s.message.TextSize = 12

	quick := newButton("Open anywhere   ⌘K", lookGhost, s.quickOpen)
	quick.look.stroke = colLine
	top := vbox(0, bar(colPanel, 44, hbox(0, layout.NewSpacer(), quick)), line())
	tabs := container.NewHScroll(pad(6, 0, 10, 10, s.tabbar))
	main := container.NewBorder(vbox(0, container.NewStack(canvas.NewRectangle(colSide), tabs), line()), nil, nil, nil, s.body)
	side := container.NewBorder(nil, nil, nil, line(), s.sidebar())
	s.win.SetContent(container.NewStack(canvas.NewRectangle(colBg),
		container.NewBorder(top, vbox(0, line(), bar(colPanel, 28, s.message)), side, nil, main)))
	s.win.Resize(fyne.NewSize(1180, 740))

	cmd := func(key fyne.KeyName, f func()) {
		s.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierSuper}, func(fyne.Shortcut) { f() })
	}
	cmd(fyne.KeyK, s.quickOpen)
	cmd(fyne.KeyS, s.commit)
	cmd(fyne.KeyReturn, s.run)

	s.OpenTable("local-postgres", "rowlark_test", "users")
	return s
}

func (s *App) Run() { s.win.ShowAndRun() }

func (s *App) say(msg string, bad bool) {
	s.message.Text, s.message.Color = msg, colMuted
	if bad {
		s.message.Color = colBad
	}
	s.message.Refresh()
}

func (s *App) conn(name string) model.Connection {
	i := slices.IndexFunc(s.conns, func(c model.Connection) bool { return c.Name == name })
	return s.conns[max(i, 0)]
}

func dataKey(conn, db, name string) string { return conn + "\x00" + db + "\x00" + name }

func (s *App) tableData(conn, db, name string) *model.Table {
	key := dataKey(conn, db, name)
	if s.data[key] == nil {
		s.data[key] = model.SampleTable(name)
	}
	return s.data[key]
}

func (s *App) databases(conn string) []model.Database { return s.conn(conn).Databases }

// ---------- tabs ----------

// OpenTable focuses the table's tab, or opens one.
func (s *App) OpenTable(conn, db, table string) {
	for i, t := range s.tabs {
		if t.conn == conn && t.db == db && t.table == table {
			s.cur = i
			s.render()
			return
		}
	}
	s.addTab(&tab{conn: conn, db: db, table: table, title: table, sortCol: -1, sql: "SELECT * FROM " + table + " LIMIT 100;"})
}

func (s *App) addTab(t *tab) {
	s.tabs = append(s.tabs, t)
	s.cur = len(s.tabs) - 1
	s.render()
}

func (s *App) newQuery(sql string) {
	s.seq++
	conn, db := "local-postgres", "rowlark_test"
	if t := s.current(); t != nil {
		conn, db = t.conn, t.db
	}
	s.addTab(&tab{conn: conn, db: db, title: fmt.Sprintf("Query %d", s.seq), view: viewSQL, sql: sql, sortCol: -1})
}

func (s *App) current() *tab {
	if s.cur < 0 || s.cur >= len(s.tabs) {
		return nil
	}
	return s.tabs[s.cur]
}

func (s *App) closeTab(i int) {
	t := s.tabs[i]
	// Closing must not silently lose staged edits.
	if t.table != "" && s.tableData(t.conn, t.db, t.table).Pending() > 0 {
		s.say("Commit or discard the pending changes in "+t.table+" before closing it.", true)
		return
	}
	s.tabs = slices.Delete(s.tabs, i, i+1)
	if s.cur > i || s.cur >= len(s.tabs) {
		s.cur--
	}
	s.render()
}

func (s *App) renderTabs() {
	s.tabbar.RemoveAll()
	for i, t := range s.tabs {
		title := t.title
		if t.table != "" && s.tableData(t.conn, t.db, t.table).Pending() > 0 {
			title += " ●"
		}
		l := look{colClear, colHover, colClear, colMuted}
		if i == s.cur {
			l = look{colBg, colBg, colLine, colText}
		}
		open := newButton(title, l, func() { s.cur = i; s.render() })
		open.bold, open.height = true, 32
		shut := newButton("×", lookGhost, func() { s.closeTab(i) })
		shut.height, shut.side = 22, 5
		back := rect(l.fill, l.stroke, 8)
		open.look = look{colClear, colClear, colClear, l.text}
		s.tabbar.Add(container.NewStack(back, hbox(0, open, middle(shut), fixed(6, 1, canvas.NewRectangle(colClear)))))
	}
	plus := newButton("+", lookGhost, func() { s.newQuery("") })
	plus.height, plus.side = 24, 7
	s.tabbar.Add(middle(plus))
	s.tabbar.Refresh()
	s.footer.Text = fmt.Sprintf("%d connections", len(s.conns))
	s.footer.Refresh()
	s.tree.Refresh()
}

// ---------- content ----------

func (s *App) render() {
	s.renderTabs()
	s.grid, s.editor, s.pending, s.rowCount = nil, nil, nil, nil
	t := s.current()
	var content fyne.CanvasObject
	if t == nil {
		content = container.NewCenter(label("No tabs open. Pick a table, or press + for a new query.", 13, colMuted, false, false))
	} else {
		var left fyne.CanvasObject = hbox(0)
		if t.table != "" {
			seg := hbox(2)
			for v, name := range []string{"Data", "Structure", "SQL"} {
				l := lookGhost
				if view(v) == t.view {
					l = look{colActive, colActive, colClear, colText}
				}
				b := newButton(name, l, func() { t.view = view(v); s.render() })
				b.height, b.radius, b.side, b.bold = 26, 6, 14, view(v) == t.view
				seg.Add(b)
			}
			left = middle(container.NewStack(rect(colBg, colLine, 8), pad(2, 2, 2, 2, seg)))
		}
		gap := func(o fyne.CanvasObject) fyne.CanvasObject { return pad(0, 0, 10, 0, o) }
		var tools fyne.CanvasObject = left
		switch t.view {
		case viewData:
			where := widget.NewEntry()
			where.TextStyle = fyne.TextStyle{Monospace: true}
			where.SetPlaceHolder("e.g. plan <> 'free' AND balance > 100")
			where.SetText(t.where)
			apply := func() { t.where = where.Text; s.render() }
			where.OnSubmitted = func(string) { apply() }
			boxed := container.NewStack(rect(colBg, colLine, 7), container.NewBorder(nil, nil,
				pad(0, 0, 10, 0, middle(label("WHERE", 12, colAccent, true, true))), nil,
				container.NewThemeOverride(where, bare{newTheme()})))
			tools = container.NewBorder(nil, nil, left, gap(middle(newButton("Apply", lookPrimary, apply))), gap(middle(boxed)))
			content = s.dataView(t)
		case viewStructure:
			tools = container.NewBorder(nil, nil, left, nil,
				gap(middle(label(t.conn+" › "+t.db+" › "+t.table, 12, colMuted, false, false))))
			content = s.structureView(t)
		case viewSQL:
			tools = container.NewBorder(nil, nil, left, middle(newButton("▶ Run  ⌘↵", lookPrimary, s.run)))
			content = s.sqlView(t)
		}
		content = container.NewBorder(vbox(0, bar(colPanel, 48, tools), line()), nil, nil, nil, content)
	}
	s.body.Objects = []fyne.CanvasObject{content}
	s.body.Refresh()
}

func (s *App) dataView(t *tab) fyne.CanvasObject {
	data := s.tableData(t.conn, t.db, t.table)
	rows, err := data.View(t.where, t.sortCol, t.sortDesc)
	if err != nil {
		s.say(err.Error(), true)
	}
	g := newGrid(data, rows)
	g.sortCol, g.sortDesc = t.sortCol, t.sortDesc
	s.grid = g
	g.onSort = func(col int) {
		// Click cycles ascending, descending, unsorted.
		switch {
		case t.sortCol != col:
			t.sortCol, t.sortDesc = col, false
		case !t.sortDesc:
			t.sortDesc = true
		default:
			t.sortCol = -1
		}
		s.render()
	}
	g.onChange = s.changed
	g.onCopy = s.copy
	g.onMenu = s.menu

	s.pending = hbox(8)
	s.rowCount = canvas.NewText("", colMuted)
	add := newButton("+ Row", lookPlain, s.addRow)
	refresh := newButton("Refresh", lookPlain, func() { s.render(); s.say("Refreshed sample data.", false) })
	bottom := vbox(0, line(), bar(colPanel, 44,
		hbox(10, add, refresh, layout.NewSpacer(), s.pending, layout.NewSpacer(), middle(s.rowCount))))
	s.updatePending()
	return container.NewBorder(nil, bottom, nil, nil, container.NewClip(g))
}

func (s *App) updatePending() {
	t := s.current()
	if s.pending == nil || t == nil {
		return
	}
	data := s.tableData(t.conn, t.db, t.table)
	s.pending.RemoveAll()
	if n := data.Pending(); n > 0 {
		s.pending.Add(middle(label(fmt.Sprintf("%d pending", n), 13, colWarn, false, false)))
		s.pending.Add(newButton("Review SQL", lookPlain, s.review))
		s.pending.Add(newButton("Discard", lookGhost, func() { data.Discard(); s.render() }))
		s.pending.Add(newButton("Commit  ⌘S", lookWarn, s.commit))
	}
	s.pending.Refresh()
	s.rowCount.Text = fmt.Sprintf("%d of %d rows", len(s.grid.rows), len(data.Rows))
	s.rowCount.Refresh()
}

// changed redraws after an edit without losing the scroll position.
func (s *App) changed() {
	t := s.current()
	data := s.tableData(t.conn, t.db, t.table)
	// Keep the on-screen order; only drop rows that were removed outright.
	s.grid.rows = slices.DeleteFunc(s.grid.rows, func(r *model.Row) bool { return !slices.Contains(data.Rows, r) })
	s.grid.Refresh()
	s.updatePending()
	s.renderTabs()
}

func (s *App) showNewRow(r *model.Row) {
	s.grid.rows = append(s.grid.rows, r)
	s.grid.selRow, s.grid.selCol = len(s.grid.rows)-1, 1
	s.grid.top = len(s.grid.rows)
	s.grid.clamp()
	s.changed()
}

func (s *App) addRow() {
	if s.grid != nil {
		s.showNewRow(s.grid.table.AddRow())
	}
}

func (s *App) copy(text string) {
	s.fyne.Clipboard().SetContent(text)
	s.say("Copied.", false)
}

func (s *App) menu(r *model.Row, col int, at fyne.Position) {
	g := s.grid
	t := s.current()
	del := "Delete row"
	if r.Deleted {
		del = "Undo delete"
	}
	edit := fyne.NewMenuItem("Edit cell", g.startEdit)
	edit.Disabled = r.Deleted
	null := fyne.NewMenuItem("Set to NULL", func() { g.table.Set(r, col, model.Null); s.changed() })
	null.Disabled = r.Deleted || !g.table.Columns[col].Nullable
	dup := fyne.NewMenuItem("Duplicate row", func() { s.showNewRow(g.table.Duplicate(r)) })
	dup.Disabled = r.Deleted
	s.lastMenu = fyne.NewMenu("", edit, null,
		fyne.NewMenuItem("Copy value", func() { s.copy(r.Get(col).String()) }),
		fyne.NewMenuItem("Copy row as INSERT", func() { s.copy(g.table.Insert(r, s.conn(t.conn).Dialect())) }),
		dup, fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem(del, func() { g.table.ToggleDelete(r); s.changed() }),
	)
	widget.ShowPopUpMenuAtPosition(s.lastMenu, s.win.Canvas(), at)
}

// ---------- structure ----------

func (s *App) structureView(t *tab) fyne.CanvasObject {
	data := s.tableData(t.conn, t.db, t.table)
	cols := container.NewGridWithColumns(4)
	head := func(text string) {
		cols.Add(widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	}
	for _, h := range []string{"Name", "Type", "Null", "Key"} {
		head(h)
	}
	for i, c := range data.Columns {
		null, key := "NOT NULL", ""
		if c.Nullable {
			null = "NULL"
		}
		if i == 0 {
			key = "PK"
		}
		for _, v := range []string{c.Name, c.Type, null, key} {
			cols.Add(widget.NewLabel(v))
		}
	}
	return container.NewVScroll(container.NewPadded(container.NewVBox(cols, widget.NewSeparator(),
		widget.NewLabel("Indexes:  "+t.table+"_pkey (id)  PRIMARY"))))
}

// ---------- SQL ----------

// sqlEntry adds ⌘↵ to Fyne's multi-line editor.
type sqlEntry struct {
	widget.Entry
	run func()
}

func (e *sqlEntry) TypedShortcut(sc fyne.Shortcut) {
	if c, ok := sc.(*desktop.CustomShortcut); ok && c.KeyName == fyne.KeyReturn {
		e.run()
		return
	}
	e.Entry.TypedShortcut(sc)
}

func (s *App) sqlView(t *tab) fyne.CanvasObject {
	e := &sqlEntry{run: s.run}
	e.MultiLine = true
	e.TextStyle = fyne.TextStyle{Monospace: true}
	e.ExtendBaseWidget(e)
	e.SetText(t.sql)
	e.OnChanged = func(text string) { t.sql = text }
	s.editor = e

	status := t.status
	if status == "" {
		status = "Ready. Sample data answers: SELECT * FROM table [LIMIT n]"
	}
	var result fyne.CanvasObject = layout.NewSpacer()
	if t.result != nil {
		g := newGrid(t.result, t.result.Rows)
		g.readOnly, g.onCopy = true, s.copy
		result = container.NewClip(g)
	}
	split := container.NewVSplit(e, container.NewBorder(widget.NewLabel(status), nil, nil, nil, result))
	split.Offset = 0.32
	return split
}

// run executes the selection if there is one, otherwise the whole editor.
func (s *App) run() {
	t := s.current()
	if t == nil || s.editor == nil {
		return
	}
	sql := s.editor.SelectedText()
	if strings.TrimSpace(sql) == "" {
		sql = s.editor.Text
	}
	why := model.Destructive(sql)
	if why == "" {
		s.execute(t, sql)
		return
	}
	// A prompt only: Confirm always runs it and the server decides.
	s.confirm(why, sql, func() { s.execute(t, sql) })
}

func (s *App) execute(t *tab, sql string) {
	t.result = nil
	name, limit, ok := model.ParseSample(sql)
	if !ok {
		t.status = "Not run: there is no database yet. Sample data answers: SELECT * FROM table [LIMIT n]"
	} else {
		src := s.tableData(t.conn, t.db, name)
		// A query returns what is saved: no new rows, staged edits or delete marks.
		var rows []*model.Row
		for _, r := range src.Rows {
			if !r.New {
				rows = append(rows, &model.Row{Values: slices.Clone(r.Values)})
			}
		}
		if limit >= 0 && limit < len(rows) {
			rows = rows[:limit]
		}
		t.result = &model.Table{Name: name, Columns: src.Columns, Rows: rows}
		t.status = fmt.Sprintf("%d rows (sample data)", len(rows))
	}
	s.render()
}

func (s *App) commit() {
	t := s.current()
	if t == nil || t.table == "" || t.view != viewData {
		return
	}
	if s.grid != nil {
		s.grid.finishEdit(true)
	}
	data := s.tableData(t.conn, t.db, t.table)
	if n := data.Pending(); n > 0 {
		data.Apply()
		s.render()
		s.say(fmt.Sprintf("%d changes applied to sample data (nothing was sent to a database).", n), false)
	}
}
