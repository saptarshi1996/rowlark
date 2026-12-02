package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// label is one line of text. Bold is drawn twice, half a point apart, because
// Fyne cannot pick the bold weight inside Apple's variable system font.
func label(s string, size float32, c colorT, bold, mono bool) fyne.CanvasObject {
	make := func() *canvas.Text {
		t := canvas.NewText(s, c)
		t.TextSize, t.TextStyle = size, fyne.TextStyle{Monospace: mono}
		return t
	}
	if !bold {
		return make()
	}
	return container.NewStack(make(), container.New(layout.NewCustomPaddedLayout(0, 0, 0.4, 0), make()))
}

func rect(fill, stroke colorT, radius float32) *canvas.Rectangle {
	r := canvas.NewRectangle(fill)
	r.CornerRadius = radius
	if stroke != colClear {
		r.StrokeColor, r.StrokeWidth = stroke, 1
	}
	return r
}

func pad(top, bottom, left, right float32, o ...fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), o...)
}

func hbox(gap float32, o ...fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedHBoxLayout(gap), o...)
}

func vbox(gap float32, o ...fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedVBoxLayout(gap), o...)
}

func middle(o fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedVBoxLayout(0), layout.NewSpacer(), o, layout.NewSpacer())
}

func fixed(w, h float32, o fyne.CanvasObject) *fyne.Container {
	return container.NewGridWrap(fyne.NewSize(w, h), o)
}

func line() fyne.CanvasObject {
	r := canvas.NewRectangle(colLine)
	r.SetMinSize(fyne.NewSize(1, 1))
	return r
}

// bar is a panel of a fixed height with its content centred vertically.
func bar(bg colorT, height float32, o fyne.CanvasObject) fyne.CanvasObject {
	back := canvas.NewRectangle(bg)
	back.SetMinSize(fyne.NewSize(0, height))
	return container.NewStack(back, pad(0, 0, 14, 14, middle(o)))
}

type look struct {
	fill, hover, stroke, text colorT
}

var (
	lookPlain   = look{colRaised, colHover, colLine, colText}
	lookPrimary = look{colAccent, rgb(0x82b5ff), colAccent, colOnAccent}
	lookWarn    = look{colWarn, rgb(0xf8c77d), colWarn, rgb(0x1a1204)}
	lookGhost   = look{colClear, colHover, colClear, colMuted}
)

// button is a rounded, clickable box styled like the prototype's.
type button struct {
	widget.BaseWidget
	Text    string
	look    look
	bold    bool
	radius  float32
	height  float32
	side    float32 // space left and right of the text
	onTap   func()
	hovered bool
	back    *canvas.Rectangle
}

func newButton(text string, l look, onTap func()) *button {
	b := &button{Text: text, look: l, radius: 7, height: 30, side: 12, onTap: onTap}
	b.bold = l == lookPrimary || l == lookWarn
	b.ExtendBaseWidget(b)
	return b
}

func (b *button) CreateRenderer() fyne.WidgetRenderer {
	b.back = rect(b.look.fill, b.look.stroke, b.radius)
	b.back.SetMinSize(fyne.NewSize(0, b.height))
	text := label(b.Text, 13, b.look.text, b.bold, false)
	return widget.NewSimpleRenderer(container.NewStack(b.back,
		pad(0, 0, b.side, b.side, middle(hbox(0, layout.NewSpacer(), text, layout.NewSpacer())))))
}

func (b *button) Tapped(*fyne.PointEvent) {
	if b.onTap != nil {
		b.onTap()
	}
}
func (b *button) Cursor() desktop.Cursor         { return desktop.PointerCursor }
func (b *button) MouseIn(*desktop.MouseEvent)    { b.paint(true) }
func (b *button) MouseMoved(*desktop.MouseEvent) {}
func (b *button) MouseOut()                      { b.paint(false) }

func (b *button) paint(hovered bool) {
	b.hovered = hovered
	if b.back == nil {
		return
	}
	b.back.FillColor = b.look.fill
	if hovered {
		b.back.FillColor = b.look.hover
	}
	b.back.Refresh()
}
