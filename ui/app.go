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

	tree     *widget.Tree
	filter   *widget.Entry
	tabbar   *fyne.Container
	body     *fyne.Container
	message  *canvas.Text
	grid     *grid
	editor   *sqlEntry
	pending  *fyne.Container
	rowCount *widget.Label
	lastMenu *fyne.Menu // the open right-click menu
}

// New builds the window on sample data.
func New(a fyne.App) *App {
	a.Settings().SetTheme(rowTheme{})
	s := &App{fyne: a, win: a.NewWindow("Rowlark"), conns: model.SampleConnections(), data: map[string]*model.Table{}}
	s.tabbar = container.NewHBox()
	s.body = container.NewStack()
	s.message = canvas.NewText("Sample data: not connected to any database.", colMuted)
	s.message.TextSize = 12

	top := panel(colPanel, container.NewHBox(layout.NewSpacer(), widget.NewButton("Open anywhere  ⌘K", s.quickOpen)))
	main := container.NewBorder(panel(colSide, container.NewHScroll(s.tabbar)), nil, nil, nil, s.body)
	split := container.NewHSplit(s.sidebar(), main)
	split.Offset = 0.22
	s.win.SetContent(container.NewBorder(top, panel(colPanel, container.NewPadded(s.message)), nil, nil, split))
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

func panel(bg colorT, o fyne.CanvasObject) fyne.CanvasObject {
	return container.NewStack(canvas.NewRectangle(bg), o)
}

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

func (s *App) tableData(conn, db, name string) *model.Table {
	key := conn + "\x00" + db + "\x00" + name
	if s.data[key] == nil {
		s.data[key] = model.SampleTable(name)
	}
	return s.data[key]
}

// ---------- sidebar ----------

// Tree ids are the path joined by "/": connection, database, table.
func (s *App) children(id string) []string {
	needle := strings.ToLower(strings.TrimSpace(s.filter.Text))
	match := func(parts ...string) bool {
		return needle == "" || strings.Contains(strings.ToLower(strings.Join(parts, " ")), needle)
	}
	var out []string
	parts := strings.Split(id, "/")
	for _, c := range s.conns {
		for _, d := range c.Databases {
			for _, t := range d.Tables {
				if !match(c.Name, d.Name, t) {
					continue
				}
				var child string
				switch {
				case id == "":
					child = c.Name
				case len(parts) == 1 && parts[0] == c.Name:
					child = id + "/" + d.Name
				case len(parts) == 2 && parts[0] == c.Name && parts[1] == d.Name:
					child = id + "/" + t
				default:
					continue
				}
				if !slices.Contains(out, child) {
					out = append(out, child)
				}
			}
		}
	}
	return out
}

func (s *App) sidebar() fyne.CanvasObject {
	s.filter = widget.NewEntry()
	s.filter.SetPlaceHolder("Filter everything")
	s.tree = widget.NewTree(
		s.children,
		func(id string) bool { return strings.Count(id, "/") < 2 },
		func(bool) fyne.CanvasObject { return widget.NewLabel("") },
		func(id string, _ bool, o fyne.CanvasObject) {
			parts := strings.Split(id, "/")
			text := parts[len(parts)-1]
			if len(parts) == 1 {
				text += "   " + s.conn(text).Version
			}
			o.(*widget.Label).SetText(text)
		},
	)
	s.tree.OnSelected = func(id string) {
		if p := strings.Split(id, "/"); len(p) == 3 {
			s.OpenTable(p[0], p[1], p[2])
		} else {
			s.tree.ToggleBranch(id)
			s.tree.Unselect(id)
		}
	}
	s.filter.OnChanged = func(text string) {
		if text != "" {
			s.tree.OpenAllBranches()
		}
		s.tree.Refresh()
	}
	s.tree.OpenBranch("local-postgres")
	s.tree.OpenBranch("local-postgres/rowlark_test")
	add := widget.NewButton("+", s.newConnection)
	return panel(colSide, container.NewBorder(
		container.NewPadded(container.NewBorder(nil, nil, nil, add, s.filter)),
		container.NewPadded(widget.NewLabel(fmt.Sprintf("%d connections", len(s.conns)))),
		nil, nil, s.tree))
}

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
		open := widget.NewButton(title, func() { s.cur = i; s.render() })
		open.Importance = widget.LowImportance
		if i == s.cur {
			open.Importance = widget.MediumImportance
		}
		shut := widget.NewButton("×", func() { s.closeTab(i) })
		shut.Importance = widget.LowImportance
		s.tabbar.Add(container.NewHBox(open, shut))
	}
	s.tabbar.Add(widget.NewButton("+", func() { s.newQuery("") }))
	s.tabbar.Refresh()
}

// ---------- content ----------

func (s *App) render() {
	s.renderTabs()
	s.grid, s.editor, s.pending, s.rowCount = nil, nil, nil, nil
	t := s.current()
	var content fyne.CanvasObject
	if t == nil {
		content = container.NewCenter(widget.NewLabel("No tabs open. Pick a table, or press + for a new query."))
	} else {
		var bar []fyne.CanvasObject
		if t.table != "" {
			for v, name := range []string{"Data", "Structure", "SQL"} {
				b := widget.NewButton(name, func() { t.view = view(v); s.render() })
				if view(v) == t.view {
					b.Importance = widget.HighImportance
				}
				bar = append(bar, b)
			}
		}
		left := container.NewHBox(bar...)
		var tools fyne.CanvasObject = left
		switch t.view {
		case viewData:
			where := widget.NewEntry()
			where.SetPlaceHolder("e.g. plan <> 'free' AND balance > 100")
			where.SetText(t.where)
			apply := func() { t.where = where.Text; s.render() }
			where.OnSubmitted = func(string) { apply() }
			b := widget.NewButton("Apply", apply)
			b.Importance = widget.HighImportance
			tools = container.NewBorder(nil, nil, container.NewHBox(left, widget.NewLabel("WHERE")), b, where)
			content = s.dataView(t)
		case viewStructure:
			tools = container.NewHBox(left, widget.NewLabel(t.conn+" › "+t.db+" › "+t.table))
			content = s.structureView(t)
		case viewSQL:
			run := widget.NewButton("▶ Run  ⌘↵", s.run)
			run.Importance = widget.HighImportance
			tools = container.NewBorder(nil, nil, left, run)
			content = s.sqlView(t)
		}
		content = container.NewBorder(panel(colPanel, container.NewPadded(tools)), nil, nil, nil, content)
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

	s.pending = container.NewHBox()
	s.rowCount = widget.NewLabel("")
	add := widget.NewButton("+ Row", s.addRow)
	refresh := widget.NewButton("Refresh", func() { s.render(); s.say("Refreshed sample data.", false) })
	bottom := panel(colPanel, container.NewPadded(container.NewHBox(add, refresh, layout.NewSpacer(), s.pending, layout.NewSpacer(), s.rowCount)))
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
		label := canvas.NewText(fmt.Sprintf("%d pending", n), colWarn)
		commit := widget.NewButton("Commit  ⌘S", s.commit)
		commit.Importance = widget.WarningImportance
		s.pending.Add(container.NewCenter(label))
		s.pending.Add(widget.NewButton("Review SQL", s.review))
		s.pending.Add(widget.NewButton("Discard", func() { data.Discard(); s.render() }))
		s.pending.Add(commit)
	}
	s.pending.Refresh()
	s.rowCount.SetText(fmt.Sprintf("%d of %d rows", len(s.grid.rows), len(data.Rows)))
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
	s.dialog("Are you sure?", widget.NewLabel(why+"\n\n"+sql), "Confirm", func() { s.execute(t, sql) })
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

// ---------- dialogs ----------

func (s *App) dialog(title string, content fyne.CanvasObject, confirm string, onConfirm func()) *widget.PopUp {
	var pop *widget.PopUp
	ok := widget.NewButton(confirm, func() { pop.Hide(); onConfirm() })
	ok.Importance = widget.HighImportance
	cancel := widget.NewButton("Cancel", func() { pop.Hide() })
	head := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	foot := container.NewHBox(layout.NewSpacer(), cancel, ok)
	pop = widget.NewModalPopUp(container.NewBorder(head, foot, nil, nil, content), s.win.Canvas())
	pop.Resize(fyne.NewSize(560, max(220, content.MinSize().Height+110)))
	pop.Show()
	return pop
}

func (s *App) review() {
	t := s.current()
	if t == nil || t.table == "" {
		return
	}
	stmts := s.tableData(t.conn, t.db, t.table).Statements(s.conn(t.conn).Dialect())
	text := widget.NewLabelWithStyle(strings.Join(stmts, "\n\n"), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	scroll := container.NewScroll(text)
	scroll.SetMinSize(fyne.NewSize(520, 260))
	s.dialog(fmt.Sprintf("Review changes (%d statements)", len(stmts)), scroll, "Commit", s.commit)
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

func (s *App) newConnection() {
	name, host, port, user, db := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
	name.SetText("my-database")
	host.SetText("127.0.0.1")
	port.SetText("5432")
	engine := widget.NewRadioGroup([]string{"PostgreSQL", "MySQL", "MariaDB"}, func(e string) {
		if e == "PostgreSQL" {
			port.SetText("5432")
		} else {
			port.SetText("3306")
		}
	})
	engine.Horizontal, engine.Required = true, true
	engine.SetSelected("PostgreSQL")
	form := widget.NewForm(
		widget.NewFormItem("Engine", engine), widget.NewFormItem("Name", name),
		widget.NewFormItem("Host", host), widget.NewFormItem("Port", port),
		widget.NewFormItem("User", user), widget.NewFormItem("Password", widget.NewPasswordEntry()),
		widget.NewFormItem("Database", db))
	// The password field is deliberately never read until the keychain is wired up.
	s.dialog("New connection (not saved yet)", form, "Add sample", func() {
		if strings.TrimSpace(name.Text) == "" || strings.ContainsAny(name.Text+db.Text, "/") ||
			slices.ContainsFunc(s.conns, func(c model.Connection) bool { return c.Name == name.Text }) {
			s.say("Give the connection a new name without \"/\".", true)
			return
		}
		database := db.Text
		if database == "" {
			database = "default"
		}
		s.conns = append(s.conns, model.Connection{Name: name.Text, Engine: engine.Selected, Version: engine.Selected,
			Databases: []model.Database{{Name: database, Tables: []string{"users"}}}})
		s.tree.Refresh()
		s.OpenTable(name.Text, database, "users")
	})
}

type hit struct{ conn, db, table string }

func (s *App) search(q string) []hit {
	var out []hit
	for _, c := range s.conns {
		for _, d := range c.Databases {
			for _, t := range d.Tables {
				if strings.Contains(strings.ToLower(c.Name+" "+d.Name+" "+t), strings.ToLower(q)) {
					out = append(out, hit{c.Name, d.Name, t})
				}
			}
		}
	}
	return out
}

func (s *App) quickOpen() {
	hits := s.search("")
	var pop *widget.PopUp
	list := widget.NewList(
		func() int { return len(hits) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i int, o fyne.CanvasObject) {
			o.(*widget.Label).SetText(hits[i].table + "   —   " + hits[i].conn + " / " + hits[i].db)
		})
	open := func(i int) {
		if i < len(hits) {
			pop.Hide()
			s.OpenTable(hits[i].conn, hits[i].db, hits[i].table)
		}
	}
	list.OnSelected = open
	in := widget.NewEntry()
	in.SetPlaceHolder("Search connections and tables, then press Return")
	in.OnChanged = func(q string) { hits = s.search(q); list.UnselectAll(); list.Refresh() }
	in.OnSubmitted = func(string) { open(0) }
	closeB := widget.NewButton("Close", func() { pop.Hide() })
	pop = widget.NewModalPopUp(container.NewBorder(in, closeB, nil, nil, list), s.win.Canvas())
	pop.Resize(fyne.NewSize(600, 420))
	pop.Show()
	s.win.Canvas().Focus(in)
}
