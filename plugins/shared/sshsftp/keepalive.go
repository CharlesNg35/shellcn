package sshsftp

import (
	"fmt"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	keepaliveIntervalField = "keepalive_interval"
	keepaliveCountMaxField = "keepalive_count_max"
	defaultKeepalive       = 30 * time.Second
	defaultKeepaliveMax    = 3
)

// keepalive mirrors OpenSSH's ServerAliveInterval and ServerAliveCountMax:
// every interval each connection asks the server for a reply, and after max
// unanswered asks in a row it is closed, which the pool sees as a drop and
// redials. A zero interval turns it off.
type keepalive struct {
	interval time.Duration
	max      int
}

// ConnectionGroup declares the connection health settings.
func ConnectionGroup() plugin.Group {
	return plugin.Group{Name: "Connection", Fields: []plugin.Field{
		{
			Key: keepaliveIntervalField, Label: "Keepalive interval (seconds)", Type: plugin.FieldNumber, Default: int(defaultKeepalive / time.Second),
			Help:       "How often each SSH connection checks that the server still answers, like ServerAliveInterval. 0 turns it off.",
			Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 0}, {Type: plugin.ValidatorMax, Value: 3600}},
		},
		{
			Key: keepaliveCountMaxField, Label: "Unanswered keepalives before reconnecting", Type: plugin.FieldNumber, Default: defaultKeepaliveMax,
			Help:       "A connection whose server misses this many keepalives in a row is dropped and opened again, like ServerAliveCountMax.",
			Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 30}},
		},
	}}
}

func parseKeepalive(cfg plugin.ConnectConfig) (keepalive, error) {
	k := keepalive{interval: defaultKeepalive, max: defaultKeepaliveMax}
	if seconds, ok := cfg.Int(keepaliveIntervalField); ok {
		if seconds < 0 || seconds > 3600 {
			return keepalive{}, fmt.Errorf("%w: the keepalive interval must be between 0 and 3600 seconds", plugin.ErrInvalidInput)
		}
		k.interval = time.Duration(seconds) * time.Second
	}
	if n, ok := cfg.Int(keepaliveCountMaxField); ok && n != 0 {
		if n < 1 || n > 30 {
			return keepalive{}, fmt.Errorf("%w: the keepalive count must be between 1 and 30", plugin.ErrInvalidInput)
		}
		k.max = n
	}
	return k, nil
}

// watch runs the keepalive for one pooled connection until it dies or the
// session closes.
func (s *Session) watch(pc *pooledClient) {
	if s.alive.interval <= 0 {
		return
	}
	plugin.Go("ssh keepalive", func() { s.keepAlive(pc, s.alive) })
}

func (s *Session) keepAlive(pc *pooledClient, k keepalive) {
	ticker := time.NewTicker(k.interval)
	defer ticker.Stop()
	missed := 0
	for {
		select {
		case <-pc.dead:
			return
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
		replied := make(chan struct{})
		plugin.Go("ssh keepalive request", func() {
			// Any reply, even a refusal, proves the server is there.
			if _, _, err := pc.client.SendRequest("keepalive@openssh.com", true, nil); err == nil {
				close(replied)
			}
		})
		select {
		case <-replied:
			missed = 0
			continue
		case <-pc.dead:
			return
		case <-s.ctx.Done():
			return
		case <-time.After(k.interval):
		}
		if missed++; missed >= k.max {
			_ = pc.client.Close()
			return
		}
	}
}
