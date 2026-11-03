package theme

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

var (
	Background    = tcell.NewHexColor(0x111722)
	Foreground    = tcell.NewHexColor(0xcad3e0)
	BaseStyle     = tcell.StyleDefault.Background(Background).Foreground(Foreground)
	HeaderStyle   = BaseStyle.Background(tcell.NewHexColor(0x243147)).Foreground(tcell.NewHexColor(0xb8d5ff)).Bold(true)
	SelectedStyle = BaseStyle.Background(tcell.NewHexColor(0x345789)).Foreground(tcell.ColorWhite)
	BorderColor   = tcell.NewHexColor(0x35445c)
	FocusColor    = tcell.NewHexColor(0x7aa2f7)
)

func ClearRect(screen tcell.Screen, x, y, w, h int, style tcell.Style) {
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			screen.SetContent(col, row, ' ', nil, style)
		}
	}
}

// putClip never visits offscreen columns and stops scanning a value at the right
// edge. Work per frame is bounded by the visible terminal cells.
func PutClip(screen tcell.Screen, text string, x, y, left, right int, style tcell.Style) {
	g := uniseg.NewGraphemes(text)
	for x < right && g.Next() {
		width := g.Width()
		runes := g.Runes()
		if x >= left && x+width <= right && len(runes) > 0 {
			if runes[0] >= 32 {
				screen.SetContent(x, y, runes[0], runes[1:], style)
			}
		}
		x += width
	}
}
