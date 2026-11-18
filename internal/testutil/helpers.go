package testutil

import (
	"sync"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func ValuePtr(s string) *string { return &s }

// tcell's simulation screen does not lock its clipboard.
type simulationScreen struct {
	tcell.SimulationScreen
	clipboardMu sync.Mutex
}

func (s *simulationScreen) SetClipboard(data []byte) {
	s.clipboardMu.Lock()
	defer s.clipboardMu.Unlock()
	s.SimulationScreen.SetClipboard(data)
}

func (s *simulationScreen) GetClipboard() {
	s.clipboardMu.Lock()
	defer s.clipboardMu.Unlock()
	s.SimulationScreen.GetClipboard()
}

func (s *simulationScreen) GetClipboardData() []byte {
	s.clipboardMu.Lock()
	defer s.clipboardMu.Unlock()
	return s.SimulationScreen.GetClipboardData()
}

func Simulation(t testing.TB, w, h int) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(w, h)
	t.Cleanup(s.Fini)
	return &simulationScreen{SimulationScreen: s}
}
