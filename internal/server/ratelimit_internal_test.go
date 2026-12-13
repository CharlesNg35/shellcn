package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

func TestLoginLimitHoldsWhenForwardedAddressesRotate(t *testing.T) {
	webproxy.SetTrustedProxies([]netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")})
	t.Cleanup(func() { webproxy.SetTrustedProxies(nil) })
	s := &Server{
		loginLimiter:     newRateLimiter(rate.Every(time.Hour), 2),
		peerLoginLimiter: newRateLimiter(rate.Every(time.Hour), 5),
	}
	h := s.loginRateLimit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	refused := 0
	for i := range 20 {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		r.RemoteAddr = "198.51.100.7:4000"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused != 15 {
		t.Fatalf("a peer rotating its forwarded address had %d of 20 attempts refused, want 15 (peer budget 5)", refused)
	}
}
