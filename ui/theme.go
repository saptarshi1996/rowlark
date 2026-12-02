// Package ui is the Fyne interface. All colours and fonts live in this file:
// dark only, with values taken from the design prototype.
package ui

import (
	"image/color"
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

type colorT = color.NRGBA

func rgb(v uint32) colorT {
	return colorT{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

var (
	colBg       = rgb(0x0f1115)
	colPanel    = rgb(0x14171d)
	colSide     = rgb(0x12151a)
	colRaised   = rgb(0x1b1f27)
	colHover    = rgb(0x20252e)
	colHead     = rgb(0x171a21)
	colActive   = rgb(0x252a33)
	colLine     = rgb(0x252a33)
	colLine2    = rgb(0x2d3340)
	colRowLine  = rgb(0x1a1e25)
	colText     = rgb(0xe6e8ee)
	colText2    = rgb(0xc7cbd6)
	colMuted    = rgb(0x8b92a3)
	colFaint    = rgb(0x5f6676)
	colAccent   = rgb(0x6ea8fe)
	colOnAccent = rgb(0x0b1220)
	colPillOn   = rgb(0x222d41)
	colWarn     = rgb(0xf5b85c)
	colBad      = rgb(0xf87171)
	colOK       = rgb(0x4ade80)
	colRowSel   = rgb(0x1b2536)
	colStagedBg = rgb(0x39301f)
	colNewBg    = rgb(0x151c29)
	colDelBg    = rgb(0x1f1518)
	colClear    = colorT{}
)

// systemFont loads one of macOS's own fonts. On other systems the file is not
// there and Fyne's bundled font is used.
func systemFont(path string) fyne.Resource {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return fyne.NewStaticResource(path, data)
}

type rowTheme struct{ sans, mono fyne.Resource }

func newTheme() rowTheme {
	return rowTheme{
		sans: systemFont("/System/Library/Fonts/SFNS.ttf"),
		mono: systemFont("/System/Library/Fonts/SFNSMono.ttf"),
	}
}

func (rowTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground, theme.ColorNameInputBackground:
		return colBg
	case theme.ColorNameButton:
		return colRaised
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground, theme.ColorNameHeaderBackground:
		return colHead
	case theme.ColorNamePrimary, theme.ColorNameFocus:
		return colAccent
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnWarning:
		return colOnAccent
	case theme.ColorNameForeground:
		return colText
	case theme.ColorNameSeparator:
		return colLine
	case theme.ColorNameInputBorder:
		return colLine2
	case theme.ColorNameWarning:
		return colWarn
	case theme.ColorNamePlaceHolder:
		return colFaint
	case theme.ColorNameSelection:
		return colPillOn
	case theme.ColorNameHover:
		return colorT{R: 0xff, G: 0xff, B: 0xff, A: 0x0a}
	}
	return theme.DefaultTheme().Color(n, theme.VariantDark)
}

func (t rowTheme) Font(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Symbol || s.Italic:
	case s.Monospace && t.mono != nil:
		return t.mono
	case !s.Monospace && t.sans != nil:
		return t.sans
	}
	return theme.DefaultTheme().Font(s)
}

func (rowTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

func (rowTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 13
	case theme.SizeNameInnerPadding:
		return 8
	case theme.SizeNamePadding:
		return 0 // layouts are flush; gaps are written out where wanted
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 7
	case theme.SizeNameInputBorder:
		return 1
	}
	return theme.DefaultTheme().Size(n)
}

// bare removes the box around a text field that sits inside another box.
type bare struct{ rowTheme }

func (b bare) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameInputBackground, theme.ColorNameInputBorder, theme.ColorNameFocus:
		return colClear
	}
	return b.rowTheme.Color(n, v)
}
