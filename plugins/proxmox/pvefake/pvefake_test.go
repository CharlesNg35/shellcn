package pvefake

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCountersAdvanceAtTheRateTheRRDReports(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	t1 := t0.Add(2 * time.Second)
	rate := float64(total(t1, netInWave)-total(t0, netInWave)) / 2
	want := at(t0.Add(time.Second), netInWave)
	if math.Abs(rate-want)/want > 0.01 {
		t.Fatalf("counter rate = %.0f B/s, RRD wave = %.0f B/s", rate, want)
	}
	if got := total(t0, netInWave); got <= 0 || float64(got) > netInWave[0]*float64(uptime(t0))*2 {
		t.Fatalf("counter = %d, want bytes since boot", got)
	}
}

func TestOverridesWinAndMutationsAreRecorded(t *testing.T) {
	s := New()
	s.Handle("GET /version", JSON(`{"data":{"version":"9.0.0"}}`))

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api2/json/version", nil))
	if !strings.Contains(rec.Body.String(), "9.0.0") {
		t.Fatalf("override not served: %s", rec.Body)
	}

	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api2/json/nodes/pve/status", strings.NewReader(`{"command":"reboot"}`)))
	if !strings.Contains(rec.Body.String(), UPID) {
		t.Fatalf("mutation answer = %s, want a task UPID", rec.Body)
	}
	if body, ok := s.Body(http.MethodPost, "/nodes/pve/status"); !ok || string(body) != `{"command":"reboot"}` {
		t.Fatalf("recorded body = %s, %v", body, ok)
	}

	s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api2/json/nodes/pve/qemu/100/snapshot/pre-upgrade/rollback", nil))
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, CallsPath, nil))
	if got := rec.Body.String(); !strings.Contains(got, `"Path":"/api2/json/nodes/pve/qemu/100/snapshot/pre-upgrade/rollback"`) || !strings.Contains(got, `"Body":"{\"command\":\"reboot\"}"`) {
		t.Fatalf("calls listing = %s", got)
	}
}

func TestRRDEndsWithTheEmptyMinuteInProgress(t *testing.T) {
	now := time.Date(2026, 12, 13, 15, 0, 30, 0, time.UTC)
	slots := rrdSlots(now)
	if len(slots) != rrdRows || !slots[len(slots)-1].Equal(now.Truncate(time.Minute)) {
		t.Fatalf("slots end at %v, want the current minute", slots[len(slots)-1])
	}
}
