package plugin

import (
	"context"
	"errors"
	"testing"
)

type liveSession struct{ name string }

func (*liveSession) HealthCheck(context.Context) error { return nil }
func (*liveSession) OpenChannel(context.Context, ChannelRequest) (Channel, error) {
	return nil, ErrNotSupported
}
func (*liveSession) Close() error { return nil }

type otherSession struct{ liveSession }

type borrowed struct {
	liveSession
	inner Session
}

func (h *borrowed) Session() Session { return h.inner }

func TestSessionAs(t *testing.T) {
	live := &liveSession{name: "live"}
	errMissing := errors.New("missing")
	errClosed := errors.New("closed")
	cases := []struct {
		name    string
		sess    Session
		missing error
		checks  []func(*liveSession) error
		want    *liveSession
		wantErr error
	}{
		{name: "the session itself", sess: live, want: live},
		{name: "through the borrowed handle", sess: &borrowed{inner: live}, want: live},
		{name: "through nested wrappers", sess: &borrowed{inner: &borrowed{inner: live}}, want: live},
		{name: "another plugin's session", sess: &otherSession{}, missing: errMissing, wantErr: errMissing},
		{name: "a handle around another type", sess: &borrowed{inner: &otherSession{}}, missing: errMissing, wantErr: errMissing},
		{name: "a nil session", sess: nil, wantErr: ErrSessionUnavailable},
		{name: "a handle around nil", sess: &borrowed{}, wantErr: ErrSessionUnavailable},
		{
			name: "a failing check", sess: live, wantErr: errClosed,
			checks: []func(*liveSession) error{func(*liveSession) error { return nil }, func(*liveSession) error { return errClosed }},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SessionAs(tc.sess, tc.missing, tc.checks...)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("SessionAs = %v, %v; want %v, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
	if !errors.Is(ErrSessionUnavailable, ErrUnavailable) {
		t.Fatal("ErrSessionUnavailable must classify as unavailable")
	}
}

func TestLucide(t *testing.T) {
	if got := Lucide("trash-2"); got != (Icon{Type: IconLucide, Value: "trash-2"}) {
		t.Fatalf("Lucide = %+v", got)
	}
}
