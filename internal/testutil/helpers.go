package testutil

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func ValuePtr(s string) *string { return &s }

func Simulation(t testing.TB, w, h int) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(w, h)
	t.Cleanup(s.Fini)
	return s
}
