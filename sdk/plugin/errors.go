package plugin

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Sentinel errors a handler or the core may return; the server boundary
// normalizes these to HTTP status codes.
var (
	ErrInvalidInput  = errors.New("invalid input")
	ErrNotFound      = errors.New("not found")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrConflict      = errors.New("conflict")
	ErrUnavailable   = errors.New("unavailable")
	ErrNotSupported  = errors.New("not supported")
	ErrAlreadyExists = errors.New("already exists")
	ErrTooLarge      = errors.New("too large")

	// ErrAgentUnavailable is ErrUnavailable because the connection's agent
	// tunnel is down, so the user is told to start the agent rather than to
	// check the target.
	ErrAgentUnavailable = fmt.Errorf("%w: agent tunnel down", ErrUnavailable)
)

// classifyingSentinels prefix a message that already says what went wrong
// (a driver's or server's own text). The others ("not found", "already
// exists", "conflict", "not supported") often precede a bare noun such as
// `protocol "x"` and carry the meaning, so they stay unless the message
// after them says the same again (namingSentinels).
var classifyingSentinels = []error{
	ErrInvalidInput, ErrUnauthorized, ErrForbidden, ErrUnavailable, ErrTooLarge,
}

// namingSentinels are dropped as a prefix only when the rest of the message
// repeats what they mean: "not found: collection users not found" reads
// "collection users not found", while "not found: protocol "x"" stays.
var namingSentinels = []struct {
	err   error
	words []string
}{
	{ErrNotFound, []string{"not found", "no such", "does not exist", "doesn't exist"}},
	{ErrAlreadyExists, []string{"already exists", "already exist"}},
	{ErrConflict, []string{"conflict", "conflicts", "in use"}},
	{ErrNotSupported, []string{"not supported", "unsupported", "not implemented"}},
}

// AgentOfflineMessage is how any failure caused by a lost agent tunnel reads.
const AgentOfflineMessage = "The agent for this connection is offline"

// UserMessage is an error's text for people: the "unavailable: " style
// prefixes a wrapped sentinel adds are internal classification, not part of
// the message. A bare sentinel keeps its own text.
func UserMessage(err error) string {
	if err == nil {
		return ""
	}
	// The tunnel's own cause (e.g. "session shutdown") means nothing to a user.
	if errors.Is(err, ErrAgentUnavailable) {
		return AgentOfflineMessage
	}
	msg := err.Error()
	for trimmed := true; trimmed; {
		trimmed = false
		for _, s := range classifyingSentinels {
			prefix := s.Error() + ": "
			if strings.HasPrefix(msg, prefix) && len(msg) > len(prefix) && errors.Is(err, s) {
				msg = msg[len(prefix):]
				trimmed = true
			}
		}
		for _, s := range namingSentinels {
			prefix := s.err.Error() + ": "
			if strings.HasPrefix(msg, prefix) && errors.Is(err, s.err) && repeats(msg[len(prefix):], s.words) {
				msg = msg[len(prefix):]
				trimmed = true
			}
		}
	}
	var explained *explainedError
	if errors.As(err, &explained) && msg == explained.Error() {
		return withoutResolver(explained.msg)
	}
	return withoutResolver(msg)
}

// repeats reports whether rest says one of phrases as whole words, so a
// name that only contains one (exists_log, unknown_user, "in user") does
// not count.
func repeats(rest string, phrases []string) bool {
	lower := strings.ToLower(rest)
	for _, p := range phrases {
		for from := 0; ; {
			i := strings.Index(lower[from:], p)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(p)
			if !wordRune(lower, start-1) && !wordRune(lower, end) {
				return true
			}
			from = start + 1
		}
	}
	return false
}

// wordRune reports whether the byte at i continues a word: a letter, digit
// or underscore, any non-ASCII byte counting as a letter.
func wordRune(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c == '_' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 0x80
}

// A failed Go name lookup names the resolver it asked ("lookup db on
// 10.0.0.2:53: ...") and, on a timeout, the socket it used ("dial udp
// 10.0.0.2:53", "read udp 172.17.0.3:39283->127.0.0.11:53"). Both are the
// host's own infrastructure, not the connection's, and the text survives a
// cause flattened with %v or sent across the plugin boundary as a string.
const lookupHostPort = `(?:\[[^\]\s]+\]|[^\s:\[\]]+):\d+`

var (
	resolverAddress = regexp.MustCompile(`(lookup [^\s:]+) on ` + lookupHostPort + `:`)
	lookupTransport = regexp.MustCompile(`(lookup [^\s:]+): (?:dial|read|write) (?:udp|tcp)[46]? ` + lookupHostPort + `(?:->` + lookupHostPort + `)?:`)
)

func withoutResolver(msg string) string {
	if !strings.Contains(msg, "lookup ") {
		return msg
	}
	msg = resolverAddress.ReplaceAllString(msg, "$1:")
	return lookupTransport.ReplaceAllString(msg, "$1:")
}

// Explain classifies an error with a sentinel (which sets the HTTP status)
// while its message is a sentence that reads on its own, e.g.
// Explain(ErrNotFound, "Session %d has already ended.", pid). UserMessage
// shows only the sentence; the client derives the kind from the status.
func Explain(kind error, format string, args ...any) error {
	return &explainedError{kind: kind, msg: fmt.Sprintf(format, args...)}
}

type explainedError struct {
	kind error
	msg  string
}

func (e *explainedError) Error() string { return e.kind.Error() + ": " + e.msg }
func (e *explainedError) Unwrap() error { return e.kind }
