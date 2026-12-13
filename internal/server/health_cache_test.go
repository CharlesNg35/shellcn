package server

import "testing"

func TestForgetHealthDropsOnlyTheDeletedConnection(t *testing.T) {
	s := &Server{}
	s.health.Store(healthKey("c1", "u1"), "error")
	s.health.Store(healthKey("c1", "u2"), "ok")
	s.health.Store(healthKey("c10", "u1"), "ok")
	s.forgetHealth("c1")
	for key, want := range map[string]bool{
		healthKey("c1", "u1"): false, healthKey("c1", "u2"): false, healthKey("c10", "u1"): true,
	} {
		if _, ok := s.health.Load(key); ok != want {
			t.Fatalf("cache has %q = %v, want %v", key, ok, want)
		}
	}
}
