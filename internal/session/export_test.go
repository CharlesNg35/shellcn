package session

import "time"

// SetClock replaces the manager's clock; call it before any concurrent use.
func SetClock(m *Manager, now func() time.Time) { m.now = now }

// Sweep runs one janitor pass now.
func Sweep(m *Manager) { m.sweep() }
