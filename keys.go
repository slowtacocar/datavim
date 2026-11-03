package main

import "github.com/gdamore/tcell/v2"

// Some terminal/tmux combinations report navigation keys as Kitty private-use
// codepoints via CSI-u. Normalize those to the same events as legacy CSI keys.
func normalizeNavigationKey(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() != tcell.KeyRune {
		return event
	}
	var key tcell.Key
	switch event.Rune() {
	case 57344:
		key = tcell.KeyEscape
	case 57345:
		key = tcell.KeyEnter
	case 57346:
		key = tcell.KeyTab
	case 57347:
		key = tcell.KeyBackspace
	case 57348:
		key = tcell.KeyInsert
	case 57349:
		key = tcell.KeyDelete
	case 57350:
		key = tcell.KeyLeft
	case 57351:
		key = tcell.KeyRight
	case 57352:
		key = tcell.KeyUp
	case 57353:
		key = tcell.KeyDown
	case 57354:
		key = tcell.KeyPgUp
	case 57355:
		key = tcell.KeyPgDn
	case 57356:
		key = tcell.KeyHome
	case 57357:
		key = tcell.KeyEnd
	default:
		return event
	}
	return tcell.NewEventKey(key, 0, event.Modifiers())
}
