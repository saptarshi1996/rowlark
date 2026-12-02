package ui

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	"rowlark/model"
)

const (
	headH    = float32(38)
	rowH     = float32(30)
	gutterW  = float32(52)
	textSize = float32(13)
	maxCell  = 200 // runes of one cell ever laid out; huge values are truncated
)

// grid draws only the rows on screen. The scroll position is a row number, so it
// stays exact however many rows there are (Fyne's own table does not).
type grid struct {
	widget.BaseWidget
	table    *model.Table
	rows     []*model.Row
	widths   []float32
	top      int     // first visible row
	left     float32 // horizontal scroll
	scrollY  float32 // leftover wheel movement smaller than one row
	selRow   int
	selCol   int
	sortCol  int
	sortDesc bool
	readOnly bool // query results cannot be edited

	editor           *cellEntry
	lastTap          time.Time
	lastRow, lastCol int
	resizing         int // column being resized, -1 if none

	onSort   func(col int)
	onChange func()
	onMenu   func(r *model.Row, col int, at fyne.Position)
	onCopy   func(string)
}

func newGrid(t *model.Table, rows []*model.Row) *grid {
	g := &grid{table: t, rows: rows, selRow: -1, sortCol: -1, resizing: -1}
	for _, c := range t.Columns {
		w := float32(120)
		switch {
		case c.Name == "email":
			w = 220
		case c.Type == "timestamptz":
			w = 220
		case c.Name == "name":
			w = 160
		case c.Type == "bigint":
			w = 100
		}
		g.widths = append(g.widths, w)
	}
	g.ExtendBaseWidget(g)
	return g
}

func (g *grid) visible() int { return max(1, int((g.Size().Height-headH)/rowH)) }

func (g *grid) clamp() {
	g.top = max(0, min(g.top, len(g.rows)-g.visible()))
	total := gutterW
	for _, w := range g.widths {
		total += w
	}
	g.left = max(0, min(g.left, total-g.Size().Width))
}

func (g *grid) Scrolled(e *fyne.ScrollEvent) {
	g.scrollY -= e.Scrolled.DY
	n := int(g.scrollY / rowH)
	g.scrollY -= float32(n) * rowH
	g.top += n
	g.left -= e.Scrolled.DX
	g.finishEdit(true)
	g.clamp()
	g.Refresh()
}

// hit maps a position to a row (-1 header) and column (-1 gutter, len = past the end).
func (g *grid) hit(p fyne.Position) (row, col int) {
	row = -1
	if p.Y >= headH {
		row = g.top + int((p.Y-headH)/rowH)
	}
	if p.X < gutterW {
		return row, -1
	}
	x := gutterW - g.left
	for i, w := range g.widths {
		if p.X < x+w {
			return row, i
		}
		x += w
	}
	return row, len(g.widths)
}

// edgeAt returns the column whose right edge is under x, or -1.
func (g *grid) edgeAt(x float32) int {
	edge := gutterW - g.left
	for i, w := range g.widths {
		edge += w
		if x > edge-6 && x < edge+6 {
			return i
		}
	}
	return -1
}

func (g *grid) focus() {
	if c := fyne.CurrentApp().Driver().CanvasForObject(g); c != nil {
		c.Focus(g)
	}
}

func (g *grid) Tapped(e *fyne.PointEvent) {
	row, col := g.hit(e.Position)
	g.finishEdit(true)
	if row < 0 {
		if col >= 0 && col < len(g.widths) && g.edgeAt(e.Position.X) < 0 && g.onSort != nil {
			g.onSort(col)
		}
		return
	}
	if row >= len(g.rows) || col >= len(g.widths) {
		return
	}
	double := row == g.lastRow && col == g.lastCol && time.Since(g.lastTap) < 450*time.Millisecond
	g.lastRow, g.lastCol, g.lastTap = row, col, time.Now()
	g.selRow, g.selCol = row, max(col, 0)
	g.focus()
	if double && col >= 0 {
		g.startEdit()
	}
	g.Refresh()
}

func (g *grid) TappedSecondary(e *fyne.PointEvent) {
	row, col := g.hit(e.Position)
	if row < 0 || row >= len(g.rows) || col >= len(g.widths) || g.onMenu == nil {
		return
	}
	g.finishEdit(true)
	g.selRow, g.selCol = row, max(col, 0)
	g.focus()
	g.Refresh()
	g.onMenu(g.rows[row], g.selCol, e.AbsolutePosition)
}

func (g *grid) Dragged(e *fyne.DragEvent) {
	if g.resizing < 0 {
		start := e.Position.Subtract(e.Dragged)
		if start.Y > headH {
			return
		}
		g.resizing = g.edgeAt(start.X)
		if g.resizing < 0 {
			return
		}
	}
	g.widths[g.resizing] = max(60, g.widths[g.resizing]+e.Dragged.DX)
	g.Refresh()
}
func (g *grid) DragEnd() { g.resizing = -1 }

func (g *grid) Cursor() desktop.Cursor { return desktop.DefaultCursor }
func (g *grid) FocusGained()           {}
func (g *grid) FocusLost()             {}
func (g *grid) TypedRune(rune)         {}

func (g *grid) current() *model.Row {
	if g.selRow < 0 || g.selRow >= len(g.rows) {
		return nil
	}
	return g.rows[g.selRow]
}

func (g *grid) TypedKey(k *fyne.KeyEvent) {
	r := g.current()
	if r == nil {
		return
	}
	switch k.Name {
	case fyne.KeyUp:
		g.selRow = max(0, g.selRow-1)
	case fyne.KeyDown:
		g.selRow = min(len(g.rows)-1, g.selRow+1)
	case fyne.KeyLeft:
		g.selCol = max(0, g.selCol-1)
	case fyne.KeyRight:
		g.selCol = min(len(g.widths)-1, g.selCol+1)
	case fyne.KeyReturn, fyne.KeyEnter:
		g.startEdit()
	case fyne.KeyBackspace, fyne.KeyDelete:
		if !g.readOnly {
			g.table.ToggleDelete(r)
			g.changed()
		}
		return
	default:
		return
	}
	g.top = max(min(g.top, g.selRow), g.selRow-g.visible()+1)
	g.clamp()
	g.Refresh()
}

func (g *grid) TypedShortcut(s fyne.Shortcut) {
	if _, ok := s.(*fyne.ShortcutCopy); ok && g.current() != nil && g.onCopy != nil {
		g.onCopy(g.current().Get(g.selCol).String())
	}
}

func (g *grid) changed() {
	if g.onChange != nil {
		g.onChange()
	}
}

// cellEntry is the inline editor; Escape cancels and Return saves.
type cellEntry struct {
	widget.Entry
	row      *model.Row
	col      int
	original string
	done     func(save bool)
}

func (c *cellEntry) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyEscape:
		c.done(false)
	case fyne.KeyReturn, fyne.KeyEnter:
		c.done(true)
	default:
		c.Entry.TypedKey(k)
	}
}

func (g *grid) startEdit() {
	r := g.current()
	if r == nil || g.readOnly || r.Deleted {
		return
	}
	e := &cellEntry{row: r, col: g.selCol}
	e.ExtendBaseWidget(e)
	if v := r.Get(g.selCol); !v.Null && !v.Default {
		e.original = v.Text
	}
	e.SetText(e.original)
	e.done = func(save bool) {
		g.finishEdit(save)
		g.focus()
	}
	g.editor = e
	g.Refresh()
	if c := fyne.CurrentApp().Driver().CanvasForObject(g); c != nil {
		c.Focus(e)
	}
}

func (g *grid) finishEdit(save bool) {
	e := g.editor
	if e == nil {
		return
	}
	g.editor = nil
	// An untouched editor changes nothing, so NULL does not silently become ''.
	if save && e.Text != e.original {
		g.table.Set(e.row, e.col, model.Text(e.Text))
		g.changed()
		return
	}
	g.Refresh()
}

func (g *grid) CreateRenderer() fyne.WidgetRenderer {
	r := &gridRenderer{g: g}
	r.build()
	return r
}

type gridRenderer struct {
	g       *grid
	objects []fyne.CanvasObject
}

// fit shortens text to the width. Newlines are flattened: a cell is one line.
func fit(s string, width float32, style fyne.TextStyle) string {
	r := []rune(strings.NewReplacer("\n", "↵", "\r", "", "\t", " ").Replace(s))
	cut := len(r) > maxCell
	if cut {
		r = r[:maxCell]
	}
	for len(r) > 0 {
		out := string(r)
		if cut {
			out += "…"
		}
		if fyne.MeasureText(out, textSize, style).Width <= width {
			return out
		}
		r, cut = r[:len(r)-1], true
	}
	return ""
}

func (r *gridRenderer) rect(x, y, w, h float32, c color.Color) *canvas.Rectangle {
	o := canvas.NewRectangle(c)
	o.Move(fyne.NewPos(x, y))
	o.Resize(fyne.NewSize(w, h))
	r.objects = append(r.objects, o)
	return o
}

func (r *gridRenderer) text(s string, x, y, w, h float32, c color.Color, right bool, style fyne.TextStyle) {
	s = fit(s, w-20, style)
	t := canvas.NewText(s, c)
	t.TextSize, t.TextStyle = textSize, style
	size := fyne.MeasureText(s, textSize, style)
	px := x + 10
	if right {
		px = x + w - 10 - size.Width
	}
	t.Move(fyne.NewPos(px, y+(h-size.Height)/2))
	t.Resize(size)
	r.objects = append(r.objects, t)
	if style.Bold { // see label(): the system font has no selectable bold
		again := canvas.NewText(s, c)
		again.TextSize, again.TextStyle = textSize, style
		again.Move(fyne.NewPos(px+0.4, t.Position().Y))
		again.Resize(size)
		r.objects = append(r.objects, again)
	}
}

func (r *gridRenderer) build() {
	g := r.g
	r.objects = r.objects[:0]
	size := g.Size()
	r.rect(0, 0, size.Width, size.Height, colBg)

	// Cells first; the gutter and header are drawn after so they cover scrolled content.
	var editAt *fyne.Position
	var editW float32
	last := min(len(g.rows), g.top+g.visible()+1)
	for ri := g.top; ri < last; ri++ {
		row := g.rows[ri]
		y := headH + float32(ri-g.top)*rowH
		var bg color.Color = colBg
		switch {
		case row.Deleted:
			bg = colDelBg
		case ri == g.selRow:
			bg = colRowSel
		case row.New:
			bg = colNewBg
		case ri%2 == 1:
			bg = colSide
		}
		r.rect(0, y, size.Width, rowH, bg)
		x := gutterW - g.left
		for ci, col := range g.table.Columns {
			w := g.widths[ci]
			if x+w > gutterW && x < size.Width {
				v := row.Get(ci)
				var fg color.Color = colText
				style := fyne.TextStyle{Monospace: col.Type == "timestamptz" || col.Type == "date"}
				if v.Null || v.Default {
					fg, style.Italic = colFaint, true
				}
				if row.Deleted {
					fg = colFaint
				}
				if _, staged := row.Edits[ci]; staged {
					r.rect(x, y, w, rowH, colStagedBg)
					fg = colWarn
				}
				if ri == g.selRow && ci == g.selCol {
					o := r.rect(x+1, y+1, w-2, rowH-2, color.Transparent)
					o.StrokeColor, o.StrokeWidth = colAccent, 2
				}
				r.text(v.String(), x, y, w, rowH, fg, col.Numeric(), style)
				if row.Deleted {
					r.rect(x+8, y+rowH/2, w-16, 1, colBad)
				}
				if g.editor != nil && g.editor.row == row && g.editor.col == ci {
					p := fyne.NewPos(x, y)
					editAt, editW = &p, w
				}
				r.rect(x+w-1, y, 1, rowH, colRowLine)
			}
			x += w
		}
		r.rect(0, y+rowH-1, size.Width, 1, colRowLine)
		r.rect(0, y, gutterW, rowH-1, colSide)
		label := strconv.Itoa(ri + 1)
		if row.New {
			label = "+"
		}
		r.text(label, 0, y, gutterW, rowH, colFaint, true, fyne.TextStyle{})
	}

	r.rect(0, 0, size.Width, headH, colHead)
	x := gutterW - g.left
	for ci, col := range g.table.Columns {
		w := g.widths[ci]
		if x+w > gutterW && x < size.Width {
			name := col.Name
			if ci == g.sortCol {
				if g.sortDesc {
					name += "  ▼"
				} else {
					name += "  ▲"
				}
			}
			r.text(name, x, 0, w, headH, colText, col.Numeric(), fyne.TextStyle{Bold: true})
			r.rect(x+w-1, 0, 1, headH, colLine)
		}
		x += w
	}
	r.rect(0, 0, gutterW, headH, colHead)
	r.rect(0, headH-1, size.Width, 1, colLine)
	if len(g.rows) == 0 {
		r.text("No rows.", gutterW, headH+10, 200, rowH, colMuted, false, fyne.TextStyle{})
	}
	if editAt != nil {
		g.editor.Move(*editAt)
		g.editor.Resize(fyne.NewSize(editW, rowH))
		r.objects = append(r.objects, g.editor)
	}
}

func (r *gridRenderer) Layout(fyne.Size)             { r.g.clamp(); r.build() }
func (r *gridRenderer) MinSize() fyne.Size           { return fyne.NewSize(200, headH+rowH*3) }
func (r *gridRenderer) Objects() []fyne.CanvasObject { return r.objects }
func (r *gridRenderer) Destroy()                     {}
func (r *gridRenderer) Refresh()                     { r.build(); canvas.Refresh(r.g) }
