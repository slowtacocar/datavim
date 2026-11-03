package main

import (
	"fmt"
	"os"

	"github.com/gdamore/tcell/v2"

	appconfig "datavim/internal/config"
	"datavim/internal/tui"
)

func main() {
	config, err := appconfig.Load(appconfig.Path(), true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Cannot load datavim settings:", err)
		os.Exit(1)
	}
	screen, err := tcell.NewScreen()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ui := tui.New(screen, config)
	ui.StartUpdateCheck()
	if err = ui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
