package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func (u *Workbench) editValueDialog(title, value string, isNull, nullable bool, save func(*string), cancel func()) {
	var nullBox *tview.Checkbox
	form := tview.NewForm().AddTextArea("Value", value, 52, 4, 0, func(s string) {
		value = s
		if nullBox != nil && isNull {
			isNull = false
			nullBox.SetChecked(false)
		}
	})
	if nullable {
		form.AddCheckbox("NULL", isNull, func(v bool) { isNull = v })
		nullBox = form.GetFormItemByLabel("NULL").(*tview.Checkbox)
	}
	submit := func() {
		if isNull {
			save(nil)
		} else {
			v := value
			save(&v)
		}
	}
	form.AddButton("Stage value", submit).AddButton("Cancel", cancel)
	form.SetBorder(true).SetTitle(title + "· Ctrl+Enter stages value ")
	form.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEnter && e.Modifiers()&tcell.ModCtrl != 0 {
			submit()
			return nil
		}
		return e
	})
	u.dialog(form, 76, 14)
}
