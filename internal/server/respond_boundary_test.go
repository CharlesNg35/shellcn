package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A typed error from an external plugin answers with the same status and
// message as from a built-in one.
func TestPluginBoundaryErrorsKeepStatusAndMessage(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{plugin.ErrInvalidInput, http.StatusBadRequest},
		{plugin.ErrNotFound, http.StatusNotFound},
		{plugin.ErrUnauthorized, http.StatusUnauthorized},
		{plugin.ErrForbidden, http.StatusForbidden},
		{plugin.ErrAlreadyExists, http.StatusConflict},
		{plugin.ErrConflict, http.StatusConflict},
		{plugin.ErrUnavailable, http.StatusServiceUnavailable},
		{plugin.ErrAgentUnavailable, http.StatusServiceUnavailable},
		{plugin.ErrNotSupported, http.StatusNotImplemented},
		{plugin.ErrTooLarge, http.StatusRequestEntityTooLarge},
		{context.DeadlineExceeded, http.StatusGatewayTimeout},
		{context.Canceled, statusClientClosedRequest},
	}
	for _, tc := range cases {
		sent := fmt.Errorf("%w: the plugin said why", tc.err)
		builtIn, external := httptest.NewRecorder(), httptest.NewRecorder()
		writeError(builtIn, nil, sent)
		writeError(external, nil, grpcplugin.ErrorFromStatus(grpcplugin.StatusFromError(sent)))
		if external.Code != tc.status || builtIn.Code != tc.status {
			t.Errorf("%v: built-in %d, external %d, want %d", tc.err, builtIn.Code, external.Code, tc.status)
		}
		if builtIn.Body.String() != external.Body.String() {
			t.Errorf("%v: external body %s, built-in %s", tc.err, external.Body, builtIn.Body)
		}
	}
}

func TestPluginBoundaryValidationErrorCarriesFields(t *testing.T) {
	sent := &plugin.ValidationError{Fields: []plugin.FieldError{{Field: "host", Path: "host", Message: "unreachable"}}}
	rec := httptest.NewRecorder()
	writeError(rec, nil, grpcplugin.ErrorFromStatus(grpcplugin.StatusFromError(sent)))
	var env errorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || len(env.Fields) != 1 || env.Fields[0].Field != "host" {
		t.Fatalf("status %d, envelope %+v", rec.Code, env)
	}
}
