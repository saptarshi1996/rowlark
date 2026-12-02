package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"rowlark/model"
)

func newTestApp(t *testing.T) *App {
	a := test.NewApp()
	t.Cleanup(a.Quit)
	s := New(a)
	s.grid.Resize(fyne.NewSize(900, 400))
	return s
}

// at returns the middle of a cell.
func at(g *grid, row, col int) *fyne.PointEvent {
	x := gutterW
	for i := range col {
		x += g.widths[i]
	}
	return &fyne.PointEvent{Position: fyne.NewPos(x+20, headH+rowH*float32(row)+5)}
}

func key(n fyne.KeyName) *fyne.KeyEvent { return &fyne.KeyEvent{Name: n} }

func TestEditStageCommit(t *testing.T) {
	s := newTestApp(t)
	g := s.grid
	g.Tapped(at(g, 1, 3))
	g.Tapped(at(g, 1, 3)) // double click
	if g.editor == nil {
		t.Fatal("no editor")
	}
	g.editor.SetText("gold")
	g.editor.TypedKey(key(fyne.KeyReturn))
	if g.table.Pending() != 1 || !strings.Contains(s.tabs[0].title, "users") {
		t.Fatal("edit not staged")
	}
	s.closeTab(0)
	if len(s.tabs) != 1 {
		t.Fatal("closed with pending changes")
	}
	s.review()
	s.commit()
	if g.table.Pending() != 0 || g.table.Rows[1].Values[3].Text != "gold" {
		t.Fatal("not committed")
	}
	s.closeTab(0)
	if len(s.tabs) != 0 || s.current() != nil {
		t.Fatal("not closed")
	}
}

func TestEditorKeepsNullAndEscapes(t *testing.T) {
	s := newTestApp(t)
	g := s.grid
	g.selRow, g.selCol = 5, 2 // a NULL name
	g.startEdit()
	g.finishEdit(true)
	if g.table.Pending() != 0 {
		t.Fatal("NULL changed by opening the editor")
	}
	g.startEdit()
	g.editor.SetText("x")
	g.editor.TypedKey(key(fyne.KeyEscape))
	if g.table.Pending() != 0 {
		t.Fatal("escape saved")
	}
}

func TestKeysScrollAndRows(t *testing.T) {
	s := newTestApp(t)
	g := s.grid
	g.Tapped(at(g, 0, 0))
	for range 40 {
		g.TypedKey(key(fyne.KeyDown))
	}
	if g.selRow != 40 || g.top == 0 {
		t.Fatal("did not follow selection", g.selRow, g.top)
	}
	g.TypedKey(key(fyne.KeyUp))
	g.TypedKey(key(fyne.KeyRight))
	g.TypedKey(key(fyne.KeyLeft))
	g.TypedShortcut(&fyne.ShortcutCopy{})
	if s.fyne.Clipboard().Content() != g.rows[39].Values[0].Text {
		t.Fatal("copy")
	}
	g.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.Delta{DY: -1e6}})
	if g.top != len(g.rows)-g.visible() {
		t.Fatal("scroll clamp", g.top)
	}
	g.TypedKey(key(fyne.KeyBackspace))
	s.addRow()
	if g.table.Pending() != 2 {
		t.Fatal("delete and add", g.table.Pending())
	}
	g.TappedSecondary(at(g, 0, 1))
	g.table.Discard()
}

func TestSortResizeFilter(t *testing.T) {
	s := newTestApp(t)
	g := s.grid
	head := &fyne.PointEvent{Position: fyne.NewPos(gutterW+20, 5)}
	g.Tapped(head)
	s.grid.Resize(fyne.NewSize(900, 400))
	s.grid.Tapped(head)
	if s.current().sortCol != 0 || !s.current().sortDesc {
		t.Fatal("sort")
	}
	s.grid.Resize(fyne.NewSize(900, 400))
	s.grid.Tapped(head)
	if s.current().sortCol != -1 {
		t.Fatal("unsort")
	}
	g = s.grid
	edge := gutterW + g.widths[0]
	g.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(edge+30, 5)}, Dragged: fyne.Delta{DX: 30}})
	g.DragEnd()
	if g.widths[0] != 130 {
		t.Fatal("resize", g.widths[0])
	}
	s.current().where = "plan = 'team'"
	s.render()
	if len(s.grid.rows) != 40 {
		t.Fatal("filter", len(s.grid.rows))
	}
}

func TestViewsAndQueries(t *testing.T) {
	s := newTestApp(t)
	s.current().view = viewStructure
	s.render()
	s.newQuery("select * from users limit 3")
	s.run()
	if s.current().result == nil || len(s.current().result.Rows) != 3 {
		t.Fatal("query")
	}
	s.editor.SetText("delete from users")
	s.run() // opens the prompt, runs nothing yet
	if s.win.Canvas().Overlays().Top() == nil || s.current().result == nil {
		t.Fatal("no prompt")
	}
	s.execute(s.current(), "delete from users")
	if !strings.HasPrefix(s.current().status, "Not run") {
		t.Fatal(s.current().status)
	}
	s.OpenTable("local-postgres", "rowlark_test", "users")
	if len(s.tabs) != 2 || s.cur != 0 {
		t.Fatal("tab not reused")
	}
}

func TestSidebarSearchAndDialogs(t *testing.T) {
	s := newTestApp(t)
	conns := func() (n int) {
		for _, x := range s.nodes() {
			if x.db == "" {
				n++
			}
		}
		return n
	}
	if conns() != 4 {
		t.Fatal(s.nodes())
	}
	before := len(s.nodes())
	s.choose(node{conn: "local-mysql8"})
	if len(s.nodes()) != before+1 {
		t.Fatal("did not expand")
	}
	s.tree.Resize(fyne.NewSize(260, 600))
	s.tree.Select(0) // closes local-postgres
	if len(s.nodes()) >= before {
		t.Fatal("did not collapse")
	}
	s.filter.SetText("refunds")
	got := s.nodes()
	if len(got) != 3 || got[2].table != "refunds" {
		t.Fatal(got)
	}
	s.choose(got[2])
	if s.current().table != "refunds" {
		t.Fatal("not opened")
	}
	if len(s.search("MARIADB")) != 2 {
		t.Fatal("search")
	}
	s.quickOpen()
	s.newConnection()
}

func TestFit(t *testing.T) {
	test.NewApp()
	long := fit(strings.Repeat("x", 100000), 100, fyne.TextStyle{})
	if !strings.HasSuffix(long, "…") || len(long) > maxCell+3 {
		t.Fatal(long)
	}
	if fit("a\nb", 100, fyne.TextStyle{}) != "a↵b" || model.Null.String() != "NULL" {
		t.Fatal("flatten")
	}
}

func TestQueryResultsIgnoreStagedChanges(t *testing.T) {
	s := newTestApp(t)
	d := s.grid.table
	d.Set(d.Rows[0], 3, model.Text("staged"))
	d.ToggleDelete(d.Rows[1])
	d.AddRow()
	s.newQuery("select * from users")
	s.run()
	got := s.current().result.Rows
	if len(got) != 200 || got[0].Get(3).Text == "staged" || got[1].Deleted {
		t.Fatal("results show uncommitted changes")
	}
}

func TestWindowFitsItsDefaultSize(t *testing.T) {
	s := newTestApp(t)
	s.newQuery("select * from users limit 10")
	s.run()
	if m := s.win.Content().MinSize(); m.Width > 1180 || m.Height > 740 {
		t.Fatal("content forces a bigger window:", m)
	}
}
