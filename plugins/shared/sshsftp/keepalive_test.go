package sshsftp

import (
	"errors"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestKeepaliveDropsAConnectionWhoseServerStopsAnswering(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	config := srv.config()
	config[keepaliveIntervalField] = 1
	config[keepaliveCountMaxField] = 2
	s, err := connectConfig(t, config, pluginNet{})
	if err != nil {
		t.Fatal(err)
	}
	s.poolMu.Lock()
	primary := s.primary
	s.poolMu.Unlock()

	time.Sleep(2500 * time.Millisecond)
	if !primary.alive() {
		t.Fatal("a server that answers keepalives was dropped")
	}
	srv.silent.Store(true)
	select {
	case <-primary.dead:
	case <-time.After(6 * time.Second):
		t.Fatal("the connection outlived two unanswered keepalives")
	}
}

func TestKeepaliveCanBeTurnedOff(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	srv.silent.Store(true)
	config := srv.config()
	config[keepaliveIntervalField] = 0
	s, err := connectConfig(t, config, pluginNet{})
	if err != nil {
		t.Fatal(err)
	}
	if s.alive.interval != 0 {
		t.Fatalf("keepalive interval = %v, want off", s.alive.interval)
	}
}

func TestKeepaliveSettingsAreBounded(t *testing.T) {
	for _, config := range []map[string]any{
		{keepaliveIntervalField: -1},
		{keepaliveIntervalField: 3601},
		{keepaliveCountMaxField: 31},
	} {
		if _, err := parseKeepalive(plugin.ConnectConfig{Config: config}); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%v: err = %v, want invalid input", config, err)
		}
	}
	k, err := parseKeepalive(plugin.ConnectConfig{Config: map[string]any{}})
	if err != nil || k.interval != defaultKeepalive || k.max != defaultKeepaliveMax {
		t.Fatalf("defaults = %+v, %v", k, err)
	}
}
