package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"rowlark/db"
)

func TestConnectionForm(t *testing.T) {
	s := newTestApp(t)
	s.newConnection()
	f := s.form
	f.url.SetText("postgres://alice:pw@db.example.com:6543/shop?sslmode=verify-full")
	if f.host.Text != "db.example.com" || f.port.Text != "6543" || f.user.Text != "alice" || f.pass.Text != "pw" || f.dbname.Text != "shop" {
		t.Fatal("URL not applied")
	}
	if c, err := f.config(); err != nil || c.TLS != db.TLSVerifyFull {
		t.Fatal("TLS mode lost", c.TLS, err)
	}
	f.url.SetText("nonsense")
	if f.result.Color != colBad {
		t.Fatal("bad URL not reported")
	}

	old := dial
	t.Cleanup(func() { dial = old })
	for _, fail := range []error{nil, errors.New(strings.Repeat("long ", 40))} {
		dial = func(context.Context, string, db.Config, string) (string, error) { return "v", fail }
		done := make(chan struct{})
		f.test(func() { close(done) })
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
		if (f.result.Color == colOK) != (fail == nil) || len([]rune(f.result.Text)) > 53 {
			t.Fatal(f.result.Text)
		}
	}
	f.port.SetText("x")
	f.test(func() {})
	if f.result.Color != colBad {
		t.Fatal("bad port accepted")
	}
}

func TestDialRefused(t *testing.T) {
	test.NewApp()
	c := db.NewConfig("127.0.0.1", 1, "u", "d") // nothing listens on port 1
	c.Timeout = time.Second
	for _, engine := range engines {
		if _, err := dial(context.Background(), engine, c, ""); err == nil {
			t.Fatal(engine)
		}
	}
}

func TestHoverAndFonts(t *testing.T) {
	test.NewApp()
	b := newButton("x", lookPlain, nil)
	b.paint(true) // before it is drawn
	test.WidgetRenderer(b)
	b.MouseIn(&desktop.MouseEvent{})
	if b.back.FillColor != lookPlain.hover || b.Cursor() != desktop.PointerCursor {
		t.Fatal("hover")
	}
	b.MouseMoved(&desktop.MouseEvent{})
	b.MouseOut()
	b.Tapped(nil)
	if systemFont("/no/such/font.ttf") != nil {
		t.Fatal("font")
	}
}
