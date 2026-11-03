package main

import "github.com/gdamore/tcell/v2"

func tabCycleDirection(event *tcell.EventKey) int {
	ctrl := event.Modifiers()&tcell.ModCtrl != 0
	switch event.Key() {
	case tcell.KeyCtrlLeftSq:
		return -1
	case tcell.KeyCtrlRightSq, tcell.KeyGS:
		return 1
	case tcell.KeyEscape:
		if ctrl {
			return -1
		}
	case tcell.KeyRune:
		if ctrl {
			if event.Rune() == '[' {
				return -1
			}
			if event.Rune() == ']' {
				return 1
			}
		}
	case tcell.KeyPgUp:
		if ctrl {
			return -1
		}
	case tcell.KeyPgDn:
		if ctrl {
			return 1
		}
	}
	return 0
}
