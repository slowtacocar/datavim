package tui

import (
	"context"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
)

type clipboardScreen struct {
	tcell.Screen
	mu      sync.Mutex
	pending chan string
}

// Only one OSC 52 read can be outstanding because replies have no request ID.
func (s *clipboardScreen) readClipboard(ctx context.Context) (string, bool) {
	s.mu.Lock()
	if s.pending != nil {
		s.mu.Unlock()
		return "", false
	}
	reply := make(chan string, 1)
	s.pending = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.pending = nil
		s.mu.Unlock()
	}()

	s.GetClipboard()
	timeout := time.NewTimer(500 * time.Millisecond)
	defer timeout.Stop()
	select {
	case text := <-reply:
		return text, true
	case <-timeout.C:
	case <-ctx.Done():
	}
	return "", false
}

func (s *clipboardScreen) PollEvent() tcell.Event {
	for {
		event := s.Screen.PollEvent()
		reply, ok := event.(*tcell.EventClipboard)
		if !ok {
			return event
		}
		s.mu.Lock()
		if s.pending != nil {
			select {
			case s.pending <- string(reply.Data()):
			default:
			}
		}
		s.mu.Unlock()
	}
}
