package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"rowlark/db"
	"rowlark/model"
)

// modal shows a dialog laid out as in the prototype: title and close button,
// body, then a footer. extra goes at the left of the footer.
func (s *App) modal(title string, width float32, body, extra fyne.CanvasObject, buttons ...*button) *widget.PopUp {
	var pop *widget.PopUp
	shut := newButton("×", lookGhost, func() { pop.Hide() })
	shut.height, shut.side = 26, 8
	head := bar(colHead, 54, container.NewBorder(nil, nil, label(title, 15, colText, true, false), shut))
	cancel := newButton("Cancel", lookPlain, func() { pop.Hide() })
	foot := []fyne.CanvasObject{}
	if extra != nil {
		foot = append(foot, extra)
	}
	foot = append(foot, layout.NewSpacer(), cancel)
	for _, b := range buttons {
		tap := b.onTap
		b.onTap = func() { pop.Hide(); tap() }
		foot = append(foot, b)
	}
	content := container.NewBorder(vbox(0, head, line()), vbox(0, line(), bar(colPanel, 60, hbox(10, foot...))), nil, nil,
		pad(18, 18, 20, 20, body))
	back := canvas.NewRectangle(colHead)
	back.SetMinSize(fyne.NewSize(width, 0))
	pop = widget.NewModalPopUp(container.NewStack(back, content), s.win.Canvas())
	pop.Show()
	return pop
}

func (s *App) confirm(why, sql string, run func()) {
	text := widget.NewLabelWithStyle(sql, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	text.Wrapping = fyne.TextWrapWord
	note := label("This is only a prompt. The server decides what is allowed.", 12, colMuted, false, false)
	s.modal("Are you sure?", 520, vbox(12, label(why, 13, colText, false, false), text, note), nil,
		newButton("Confirm", lookWarn, run))
}

func (s *App) review() {
	t := s.current()
	if t == nil || t.table == "" {
		return
	}
	stmts := s.tableData(t.conn, t.db, t.table).Statements(s.conn(t.conn).Dialect())
	text := widget.NewLabelWithStyle(strings.Join(stmts, "\n\n"), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	scroll := container.NewScroll(text)
	scroll.SetMinSize(fyne.NewSize(620, 280))
	s.modal(fmt.Sprintf("Review changes (%d statements)", len(stmts)), 700,
		container.NewStack(rect(colBg, colLine, 8), scroll), nil, newButton("Commit  ⌘S", lookWarn, s.commit))
}

// connForm is the New connection dialog.
type connForm struct {
	engine                                    string
	pills                                     map[string]*button
	pillBox                                   *fyne.Container
	url, name, host, port, user, pass, dbname *widget.Entry
	result                                    *canvas.Text
}

var engines = []string{"PostgreSQL", "MySQL", "MariaDB"}

func (f *connForm) pick(engine string) {
	f.engine = engine
	f.pillBox.RemoveAll()
	for _, e := range engines {
		l := look{colRaised, colHover, colLine2, colText2}
		if e == engine {
			l = look{colPillOn, colPillOn, colAccent, colText}
		}
		b := newButton(e, l, func() {
			f.pick(e)
			if e == "PostgreSQL" {
				f.port.SetText("5432")
			} else {
				f.port.SetText("3306")
			}
		})
		b.radius, b.height, b.bold = 15, 30, e == engine
		f.pills[e] = b
		f.pillBox.Add(b)
	}
	f.pillBox.Refresh()
}

// config checks the fields and turns them into connection settings.
func (f *connForm) config() (db.Config, error) {
	port, err := strconv.ParseUint(strings.TrimSpace(f.port.Text), 10, 16)
	if strings.TrimSpace(f.host.Text) == "" || err != nil || port == 0 {
		return db.Config{}, fmt.Errorf("fill in a host and a numeric port")
	}
	c := db.NewConfig(strings.TrimSpace(f.host.Text), uint16(port), f.user.Text, f.dbname.Text)
	if f.url.Text != "" {
		// Keep the URL's TLS and other options.
		parsed, _, err := db.ParsePostgresURL(f.url.Text)
		if err == nil {
			c.TLS, c.CACert, c.ClientCert, c.ClientKey = parsed.TLS, parsed.CACert, parsed.ClientCert, parsed.ClientKey
		}
	}
	return c, nil
}

// pasteURL fills the fields from a postgres:// URL.
func (f *connForm) pasteURL(raw string) {
	if raw == "" {
		return
	}
	c, password, err := db.ParsePostgresURL(raw)
	if err != nil {
		f.say(err.Error(), colBad)
		return
	}
	f.pick("PostgreSQL")
	f.host.SetText(c.Host)
	f.port.SetText(strconv.Itoa(int(c.Port)))
	f.user.SetText(c.User)
	f.pass.SetText(password)
	f.dbname.SetText(c.Database)
	f.say("", colMuted)
}

func (f *connForm) say(msg string, c colorT) {
	if r := []rune(msg); len(r) > 52 {
		msg = string(r[:52]) + "…"
	}
	f.result.Text, f.result.Color = msg, c
	f.result.Refresh()
}

// dial connects once and disconnects. It is a variable so tests can replace it.
var dial = func(ctx context.Context, engine string, c db.Config, password string) (string, error) {
	var d db.Driver
	var err error
	if engine == "PostgreSQL" {
		d, err = db.ConnectPostgres(ctx, c, password)
	} else {
		d, err = db.ConnectMySQL(ctx, c, password)
	}
	if err != nil {
		return "", err
	}
	defer d.Close()
	return d.Ping(ctx)
}

// test tries the connection without blocking the window. done is for tests.
func (f *connForm) test(done func()) {
	c, err := f.config()
	if err != nil {
		f.say(err.Error(), colBad)
		done()
		return
	}
	f.say("Testing…", colMuted)
	engine, password := f.engine, f.pass.Text
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.Timeout)
		defer cancel()
		_, err := dial(ctx, engine, c, password)
		fyne.Do(func() {
			if err != nil {
				f.say(err.Error(), colBad)
			} else {
				f.say("● Connected", colOK)
			}
			done()
		})
	}()
}

func field(title string, o fyne.CanvasObject) fyne.CanvasObject {
	return vbox(5, label(title, 12, colMuted, false, false), o)
}

func (s *App) newConnection() {
	entry := func(text string) *widget.Entry {
		e := widget.NewEntry()
		e.SetText(text)
		return e
	}
	f := &connForm{pills: map[string]*button{}, pillBox: hbox(8),
		url: entry(""), name: entry("my-database"), host: entry("127.0.0.1"), port: entry("5432"),
		user: entry(""), pass: widget.NewPasswordEntry(), dbname: entry(""), result: canvas.NewText("", colMuted)}
	f.url.SetPlaceHolder("Paste a URL: postgres://user:pass@host:5432/db")
	f.url.TextStyle = fyne.TextStyle{Monospace: true}
	f.url.OnChanged = f.pasteURL
	f.result.TextSize = 12
	f.pick("PostgreSQL")
	s.form = f
	body := vbox(14,
		f.pillBox, f.url, field("Name", f.name),
		container.NewGridWithColumns(2, pad(0, 0, 0, 6, field("Host", f.host)), pad(0, 0, 6, 0, field("Port", f.port))),
		container.NewGridWithColumns(2, pad(0, 0, 0, 6, field("User", f.user)), pad(0, 0, 6, 0, field("Password", f.pass))),
		field("Database", f.dbname),
		label("Saving is not built yet: the password is only used for Test connection.", 12, colMuted, false, false),
		f.result)
	test := newButton("Test connection", lookPlain, func() { f.test(func() {}) })
	s.modal("New connection", 520, body, test, newButton("Add sample", lookPrimary, func() { s.addSample(f) }))
}

// addSample adds a made-up connection to the sidebar. Nothing is saved.
func (s *App) addSample(f *connForm) {
	name, database := strings.TrimSpace(f.name.Text), f.dbname.Text
	if name == "" || strings.ContainsAny(name+database, "/") ||
		slices.ContainsFunc(s.conns, func(c model.Connection) bool { return c.Name == name }) {
		s.say(`Give the connection a new name without "/".`, true)
		return
	}
	if database == "" {
		database = "default"
	}
	s.conns = append(s.conns, model.Connection{Name: name, Engine: f.engine, Version: f.engine,
		Databases: []model.Database{{Name: database, Tables: []string{"users"}}}})
	s.open[node{conn: name}.id()] = true
	s.open[node{conn: name, db: database}.id()] = true
	s.OpenTable(name, database, "users")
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
	list.HideSeparators = true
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
	closeB := newButton("Close", lookGhost, func() { pop.Hide() })
	back := canvas.NewRectangle(colHead)
	back.SetMinSize(fyne.NewSize(640, 420))
	pop = widget.NewModalPopUp(container.NewStack(back,
		pad(8, 8, 8, 8, container.NewBorder(in, closeB, nil, nil, list))), s.win.Canvas())
	pop.Show()
	s.win.Canvas().Focus(in)
}
