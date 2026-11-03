package tui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"

	"datavim/internal/theme"
	"datavim/internal/workspace"
)

// Preview text is prepared when the buffer changes, not on every table frame.
func (t *workspaceTab) setBuffer(buffer workspace.BufferSnapshot) {
	t.saved.Buffer = buffer
	t.preview = [2]string{}
	next := 0
	if t.isTable() {
		t.preview[0] = "▦ " + clipPreview(t.saved.Table.Label(""), 124)
		next = 1
	}
	for _, line := range buffer.Lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		t.preview[next] = clipPreview(line, 128)
		next++
		if next == 2 {
			break
		}
	}
}
func clipPreview(text string, width int) string {
	if width < 1 {
		return ""
	}
	g := uniseg.NewGraphemes(text)
	var out strings.Builder
	cells := 0
	for g.Next() {
		piece := g.Str()
		n := g.Width()
		if piece == "\t" {
			piece = " "
			n = 1
		}
		_, end := g.Positions()
		if cells+n > width || cells+n == width && end < len(text) {
			return out.String() + "…"
		}
		out.WriteString(piece)
		cells += n
	}
	return out.String()
}

type sidebarHit struct {
	x, y, w, h int
	tab        *workspaceTab
	close      bool
}

func (h sidebarHit) contains(x, y int) bool {
	return x >= h.x && x < h.x+h.w && y >= h.y && y < h.y+h.h
}

type tabSidebar struct {
	*tview.Box
	ui              *Workbench
	start, capacity int
	lastActive      *workspaceTab
	hits            []sidebarHit
	newX, newY      int
	dragging        bool
}

func newTabSidebar(u *Workbench) *tabSidebar {
	b := &tabSidebar{Box: tview.NewBox(), ui: u}
	b.SetBorder(true).SetTitle(" Tabs ").SetBorderColor(theme.BorderColor).SetBackgroundColor(theme.Background)
	return b
}
func (b *tabSidebar) Draw(screen tcell.Screen) {
	b.Box.DrawForSubclass(screen, b)
	x, y, w, h := b.GetInnerRect()
	theme.ClearRect(screen, x, y, w, h, theme.BaseStyle)
	b.hits = nil
	if w < 6 || h < 2 {
		return
	}
	b.newX = x
	b.newY = y
	theme.ClearRect(screen, x, y, w, 1, theme.HeaderStyle)
	theme.PutClip(screen, " + New query", x, y, x, x+w, theme.HeaderStyle)
	capacity := max(1, (h-2)/4)
	active := 0
	for i, t := range b.ui.tabs {
		if t == b.ui.workspaceTab {
			active = i
		}
	}
	if b.lastActive != b.ui.workspaceTab || capacity != b.capacity {
		if active < b.start {
			b.start = active
		}
		if active >= b.start+capacity {
			b.start = active - capacity + 1
		}
	}
	b.lastActive = b.ui.workspaceTab
	b.capacity = capacity
	b.start = min(max(0, b.start), max(0, len(b.ui.tabs)-capacity))
	for i := b.start; i < len(b.ui.tabs) && i < b.start+capacity; i++ {
		tab := b.ui.tabs[i]
		row := y + 2 + (i-b.start)*4
		if row+2 >= y+h {
			break
		}
		style := theme.BaseStyle
		if tab == b.ui.workspaceTab {
			style = theme.SelectedStyle
		}
		theme.ClearRect(screen, x, row, w-1, 3, style)
		preview := tab.preview
		if preview[0] == "" {
			preview = [2]string{"Empty query", "Start typing SQL…"}
		}
		theme.PutClip(screen, clipPreview(preview[0], max(1, w-6)), x+2, row, x+2, x+w-4, style.Bold(true))
		theme.PutClip(screen, clipPreview(preview[1], max(1, w-4)), x+2, row+1, x+2, x+w-2, style)
		connection := tab.name
		if connection == "" {
			connection = "Choose a connection"
		}
		connectionStyle := style.Foreground(tcell.NewHexColor(0x99b8df))
		theme.PutClip(screen, clipPreview(connection, max(1, w-4)), x+2, row+2, x+2, x+w-2, connectionStyle)
		marker := " "
		if tab == b.ui.workspaceTab {
			marker = "›"
		}
		if tab.busy {
			marker = "*"
		} else if tab.unread {
			marker = "•"
		}
		theme.PutClip(screen, marker, x, row, x, x+1, style.Bold(true))
		theme.PutClip(screen, "×", x+w-3, row, x+w-3, x+w-2, style)
		b.hits = append(b.hits, sidebarHit{x + w - 4, row, 3, 1, tab, true}, sidebarHit{x, row, w - 1, 3, tab, false})
	}
	if len(b.ui.tabs) > capacity {
		track := max(1, h-2)
		size := max(1, track*capacity/len(b.ui.tabs))
		pos := b.start * (track - size) / max(1, len(b.ui.tabs)-capacity)
		for i := 0; i < track; i++ {
			ch := '│'
			if i >= pos && i < pos+size {
				ch = '█'
			}
			screen.SetContent(x+w-1, y+2+i, ch, nil, theme.BaseStyle.Foreground(theme.BorderColor))
		}
	}
}
func (b *tabSidebar) scrollToMouse(y int) {
	_, top, _, h := b.GetInnerRect()
	b.start = (y - top - 2) * max(0, len(b.ui.tabs)-b.capacity) / max(1, h-3)
	b.start = min(max(0, b.start), max(0, len(b.ui.tabs)-b.capacity))
}
func (b *tabSidebar) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return b.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, _ func(tview.Primitive)) (bool, tview.Primitive) {
		mx, my := event.Position()
		if !b.InRect(mx, my) && !b.dragging {
			return false, nil
		}
		if b.ui.modal {
			return true, nil
		}
		x, y, w, _ := b.GetInnerRect()
		switch action {
		case tview.MouseScrollDown:
			b.start++
		case tview.MouseScrollUp:
			b.start--
		case tview.MouseLeftDown:
			if mx == x+w-1 && my >= y+2 {
				b.dragging = true
				b.scrollToMouse(my)
				return true, b
			}
		case tview.MouseMove:
			if b.dragging {
				b.scrollToMouse(my)
				return true, b
			}
		case tview.MouseLeftUp:
			if b.dragging {
				b.dragging = false
				return true, nil
			}
		case tview.MouseLeftClick, tview.MouseLeftDoubleClick:
			if my == b.newY {
				b.ui.newTab()
			} else {
				for _, hit := range b.hits {
					if hit.contains(mx, my) {
						if hit.close {
							b.ui.closeTab(hit.tab)
						} else {
							b.ui.activateTab(hit.tab)
						}
						break
					}
				}
			}
		}
		b.start = min(max(0, b.start), max(0, len(b.ui.tabs)-b.capacity))
		return true, nil
	})
}
