package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/telemetry"
)

func TestHandlerPanicAnswers500WithARefAndNeverLogsTheValue(t *testing.T) {
	var logs bytes.Buffer
	s := &Server{deps: Deps{Logger: slog.New(slog.NewTextHandler(&logs, nil))}}
	h := telemetry.RequestIDMiddleware(s.recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("token=hunter2")
	})))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	ref := rec.Header().Get(telemetry.RequestIDHeader)
	if rec.Code != http.StatusInternalServerError || ref == "" || !strings.Contains(rec.Body.String(), "(ref "+ref+")") {
		t.Fatalf("want 500 naming ref %q, got %d %s", ref, rec.Code, rec.Body.String())
	}
	logged := logs.String()
	if strings.Contains(logged, "hunter2") {
		t.Fatalf("the panic value reached the log:\n%s", logged)
	}
	if !strings.Contains(logged, "ref="+ref) || !strings.Contains(logged, "stack=") {
		t.Fatalf("the panic was not logged with its ref and stack:\n%s", logged)
	}
}

func TestHandlerAbortStillAborts(t *testing.T) {
	s := &Server{deps: Deps{Logger: slog.New(slog.DiscardHandler)}}
	h := s.recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler { //nolint:errorlint,err113 // the sentinel itself
			t.Fatalf("recovered %v, want http.ErrAbortHandler re-panicked", rec)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}
