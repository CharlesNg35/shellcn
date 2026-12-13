package session

import "time"

// NewWithClock starts a manager whose clock is now, set before its janitor runs.
func NewWithClock(opts Options, now func() time.Time) *Manager { return newManager(opts, now) }

// Sweep runs one janitor pass now.
func Sweep(m *Manager) { m.sweep() }
