package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// find returns every object of type T under o, looking inside widgets too.
func find[T fyne.CanvasObject](o fyne.CanvasObject) (out []T) {
	if v, ok := o.(T); ok {
		out = append(out, v)
	}
	switch c := o.(type) {
	case *fyne.Container:
		for _, child := range c.Objects {
			out = append(out, find[T](child)...)
		}
	case fyne.Widget:
		for _, child := range test.WidgetRenderer(c).Objects() {
			out = append(out, find[T](child)...)
		}
	}
	return out
}

func press(t *testing.T, root fyne.CanvasObject, text string) {
	t.Helper()
	for _, b := range find[*button](root) {
		if b.Text == text {
			test.Tap(b)
			return
		}
	}
	t.Fatalf("no button %q", text)
}

func TestToolbarAndBottomButtons(t *testing.T) {
	s := newTestApp(t)
	root := func() fyne.CanvasObject { return s.win.Content() }
	overlay := func() fyne.CanvasObject { return s.win.Canvas().Overlays().Top() }

	press(t, root(), "+ Row")
	press(t, root(), "Review SQL")
	press(t, overlay(), "Cancel")
	press(t, root(), "Discard")
	press(t, root(), "Refresh")
	where := find[*widget.Entry](s.body)[0]
	where.SetText("plan = 'pro'")
	press(t, root(), "Apply")
	where = find[*widget.Entry](s.body)[0]
	where.SetText("nope = 1")
	where.OnSubmitted(where.Text)
	if s.message.Color != colBad {
		t.Fatal("bad filter not reported")
	}
	press(t, root(), "Structure")
	press(t, root(), "SQL")
	press(t, root(), "▶ Run  ⌘↵")
	s.editor.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyReturn, Modifier: fyne.KeyModifierSuper})
	s.editor.TypedShortcut(&fyne.ShortcutSelectAll{})
	s.editor.SetText("drop table users")
	press(t, root(), "▶ Run  ⌘↵")
	press(t, overlay(), "Confirm")
	press(t, s.tabbar, "+")
	press(t, s.tabbar, "users")
	press(t, s.tabbar, "×")
	press(t, s.tabbar, "×")
	if len(s.tabs) != 0 {
		t.Fatal("tabs left", len(s.tabs))
	}
	s.newQuery("")
	s.run()
}

func TestMenuItems(t *testing.T) {
	s := newTestApp(t)
	g := s.grid
	choose := func(row int, label string) {
		t.Helper()
		g.TappedSecondary(at(g, row, 2))
		defer func() {
			if top := s.win.Canvas().Overlays().Top(); top != nil {
				s.win.Canvas().Overlays().Remove(top)
			}
		}()
		for _, item := range s.lastMenu.Items {
			if item.Label == label {
				item.Action()
				return
			}
		}
		t.Fatalf("no menu item %q", label)
	}
	for _, label := range []string{"Set to NULL", "Copy value", "Copy row as INSERT", "Duplicate row", "Delete row"} {
		choose(0, label)
	}
	choose(0, "Undo delete")
	if g.table.Pending() != 2 {
		t.Fatal(g.table.Pending())
	}
}

func TestDialogsConfirm(t *testing.T) {
	s := newTestApp(t)
	overlay := func() fyne.CanvasObject { return s.win.Canvas().Overlays().Top() }
	s.newConnection()
	test.Tap(s.form.pills["MySQL"])
	if s.form.port.Text != "3306" {
		t.Fatal("port", s.form.port.Text)
	}
	test.Tap(s.form.pills["PostgreSQL"])
	press(t, overlay(), "Add sample")
	if s.current().conn != "my-database" {
		t.Fatal(s.current().conn)
	}
	s.newConnection()
	press(t, overlay(), "Add sample") // same name again
	if s.message.Color != colBad {
		t.Fatal("duplicate accepted")
	}

	s.quickOpen()
	in := find[*widget.Entry](overlay())[0]
	in.SetText("refunds")
	list := find[*widget.List](overlay())[0]
	list.Resize(fyne.NewSize(400, 200))
	list.Select(0)
	if s.current().table != "refunds" {
		t.Fatal(s.current().table)
	}
	s.quickOpen()
	in = find[*widget.Entry](overlay())[0]
	in.OnSubmitted("")
	s.quickOpen()
	press(t, overlay(), "Close")
	s.confirm("why", "drop x", func() {})
	press(t, overlay(), "×")
	s.review()
	s.commit()

	th := newTheme()
	if th.Color(theme.ColorNameSuccess, theme.VariantLight) == nil || th.Icon(theme.IconNameCancel) == nil ||
		th.Size(theme.SizeNameText) != 13 || th.Color(theme.ColorNameWarning, 0) != colWarn {
		t.Fatal("theme")
	}
}
