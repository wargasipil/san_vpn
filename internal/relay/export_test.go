package relay

import "time"

// SetClock replaces the relay's clock, for tests of what expires.
func (s *Server) SetClock(now func() time.Time) {
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

// Sweep runs what Watch runs on each tick to forget expired marks.
func (s *Server) Sweep() bool { return s.sweep() }
