package plugin

import "fmt"

// ErrSessionUnavailable is what SessionAs reports when no missing error is given.
var ErrSessionUnavailable = fmt.Errorf("%w: session unavailable", ErrUnavailable)

// SessionAs returns sess as the plugin's own session type T. Route handlers
// usually receive the core's borrowed handle, not the session Connect
// returned, so any wrapper exposing Session() Session is looked through. When
// nothing holds a T it returns missing (ErrSessionUnavailable if nil), never
// a zero T with a nil error; otherwise each check runs in order and the first
// failure is returned.
func SessionAs[T any](sess Session, missing error, checks ...func(T) error) (T, error) {
	var zero T
	s, ok := unwrapSession[T](sess)
	if !ok {
		if missing == nil {
			missing = ErrSessionUnavailable
		}
		return zero, missing
	}
	for _, check := range checks {
		if err := check(s); err != nil {
			return zero, err
		}
	}
	return s, nil
}

func unwrapSession[T any](sess Session) (T, bool) {
	for range 8 {
		if s, ok := sess.(T); ok {
			return s, true
		}
		h, ok := sess.(interface{ Session() Session })
		if !ok {
			break
		}
		inner := h.Session()
		if inner == nil || inner == sess {
			break
		}
		sess = inner
	}
	var zero T
	return zero, false
}
