// Package ui is the Fyne interface. All colours live in this file: dark only.
package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff}
}

var (
	colBg       = rgb(0x0f1115)
	colPanel    = rgb(0x14171d)
	colSide     = rgb(0x12151a)
	colRaised   = rgb(0x1b1f27)
	colHead     = rgb(0x171a21)
	colLine     = rgb(0x252a33)
	colText     = rgb(0xe6e8ee)
	colMuted    = rgb(0x8b92a3)
	colFaint    = rgb(0x5f6676)
	colAccent   = rgb(0x6ea8fe)
	colWarn     = rgb(0xf5b85c)
	colBad      = rgb(0xf87171)
	colRowSel   = rgb(0x1b2536)
	colStagedBg = rgb(0x39301f)
	colNewBg    = rgb(0x151c29)
	colDelBg    = rgb(0x1f1518)
)

type rowTheme struct{}

func (rowTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return colBg
	case theme.ColorNameButton, theme.ColorNameInputBackground:
		return colRaised
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground, theme.ColorNameHeaderBackground:
		return colHead
	case theme.ColorNamePrimary, theme.ColorNameFocus:
		return colAccent
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnWarning:
		return colBg
	case theme.ColorNameForeground:
		return colText
	case theme.ColorNameSeparator, theme.ColorNameInputBorder:
		return colLine
	case theme.ColorNameWarning:
		return colWarn
	case theme.ColorNamePlaceHolder:
		return colFaint
	case theme.ColorNameSelection:
		return colRowSel
	}
	return theme.DefaultTheme().Color(n, theme.VariantDark)
}
func (rowTheme) Font(s fyne.TextStyle) fyne.Resource     { return theme.DefaultTheme().Font(s) }
func (rowTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }
func (rowTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 13
	case theme.SizeNameInnerPadding:
		return 6
	}
	return theme.DefaultTheme().Size(n)
}

type colorT = color.NRGBA
