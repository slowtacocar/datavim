package main

import (
	"fmt"
	"os"

	"github.com/gdamore/tcell/v2"
)

func main() {
	config, err := loadConfig(configPath(), true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Cannot load datavim settings:", err)
		os.Exit(1)
	}
	screen, err := tcell.NewScreen()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ui := newWorkbench(screen, config)
	ui.startUpdateCheck()
	if err = ui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
