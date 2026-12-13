package hostmonitor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Controller changes the host: it signals and renices processes, drives
// services and reads a unit's journal. An agent started read-only refuses all
// of it with ErrReadOnly.
type Controller interface {
	SignalProcess(context.Context, ProcessSignal) error
	ReniceProcess(context.Context, ProcessRenice) error
	ControlService(context.Context, ServiceControl) error
	ServiceJournal(context.Context, JournalQuery) (io.ReadCloser, error)
}

// ProcessTarget names one process. StartedAt is the start time the process
// list reported; when set, a process that now holds the PID but started at
// another time is a different process and is left alone.
type ProcessTarget struct {
	PID       int32  `json:"pid"`
	StartedAt string `json:"startedAt,omitempty"`
}

type ProcessSignal struct {
	ProcessTarget
	Signal string `json:"signal"`
}

type ProcessRenice struct {
	ProcessTarget
	Nice int `json:"nice"`
}

type ServiceControl struct {
	Unit   string `json:"unit"`
	Action string `json:"action"`
}

// JournalQuery asks for a unit's log: the last Tail lines (0: the default),
// only those at or after Since (RFC 3339, empty: no bound), then, with Follow,
// new lines until the reader is closed.
type JournalQuery struct {
	Unit   string `json:"unit"`
	Tail   int    `json:"tail,omitempty"`
	Since  string `json:"since,omitempty"`
	Follow bool   `json:"follow,omitempty"`
}

// JournalEntry is one journal line as the agent streams it (one JSON object
// per line).
type JournalEntry struct {
	At       string `json:"at,omitempty"`
	Priority int    `json:"priority"`
	PID      string `json:"pid,omitempty"`
	Message  string `json:"message"`
}

// Errors a Controller returns, carried across the agent's HTTP API by status
// code so the gateway can tell the user what happened.
var (
	ErrInvalid     = errors.New("invalid request")
	ErrGone        = errors.New("no such process or unit")
	ErrDenied      = errors.New("permission denied on the host")
	ErrReadOnly    = errors.New("the agent is read-only")
	ErrUnsupported = errors.New("not supported on this host")
	ErrFailed      = errors.New("the host refused the request")
	// ErrOldAgent is a gateway-side error: the agent predates the endpoint.
	ErrOldAgent = errors.New("the agent does not support this; upgrade the agent")
)

// Signals are the signals a user may send, by name.
var Signals = []string{"TERM", "KILL", "HUP", "INT", "QUIT", "STOP", "CONT", "USR1", "USR2"}

const (
	MinNice = -20
	MaxNice = 19
)

// Service actions split by how much they disturb a running service.
var (
	ServiceStartActions = []string{"start", "reload", "enable"}
	ServiceStopActions  = []string{"stop", "restart", "disable"}
)

const (
	defaultJournalTail = 200
	maxJournalTail     = 10000
)

var unitName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.@\\-]{0,255}$`)

func failure(kind error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
}

func (s ProcessSignal) validate() error {
	if err := s.ProcessTarget.validate(); err != nil {
		return err
	}
	name := normalizeSignal(s.Signal)
	for _, known := range Signals {
		if name == known {
			return nil
		}
	}
	return failure(ErrInvalid, "unknown signal %q; use one of %s", s.Signal, strings.Join(Signals, ", "))
}

func (r ProcessRenice) validate() error {
	if err := r.ProcessTarget.validate(); err != nil {
		return err
	}
	if r.Nice < MinNice || r.Nice > MaxNice {
		return failure(ErrInvalid, "nice must be between %d and %d", MinNice, MaxNice)
	}
	return nil
}

func (t ProcessTarget) validate() error {
	if t.PID <= 1 {
		return failure(ErrInvalid, "process %d cannot be changed", t.PID)
	}
	return nil
}

func normalizeSignal(name string) string {
	return strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(name)), "SIG")
}

func (c ServiceControl) validate() error {
	if err := validUnit(c.Unit); err != nil {
		return err
	}
	if !ValidServiceAction(c.Action) {
		return failure(ErrInvalid, "unknown service action %q", c.Action)
	}
	return nil
}

// ValidServiceAction reports whether action is one a service may receive.
func ValidServiceAction(action string) bool {
	for _, group := range [][]string{ServiceStartActions, ServiceStopActions} {
		for _, a := range group {
			if a == action {
				return true
			}
		}
	}
	return false
}

func validUnit(unit string) error {
	if !unitName.MatchString(unit) {
		return failure(ErrInvalid, "%q is not a valid unit name", unit)
	}
	return nil
}

func (q JournalQuery) normalized() (JournalQuery, error) {
	if err := validUnit(q.Unit); err != nil {
		return q, err
	}
	switch {
	case q.Tail == 0:
		q.Tail = defaultJournalTail
	case q.Tail < 0 || q.Tail > maxJournalTail:
		return q, failure(ErrInvalid, "tail must be between 1 and %d", maxJournalTail)
	}
	return q, nil
}
