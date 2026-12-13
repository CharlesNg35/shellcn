package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const servedFingerprint = "SHA256:AB:CD"

// pinPlugin refuses to connect until its pin field holds the fingerprint the
// fake server presents.
type pinPlugin struct{}

func (pinPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "pinned", Version: "0", Title: "Pinned",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Config: plugin.Schema{Groups: []plugin.Group{{Name: "Security", Fields: []plugin.Field{
			{Key: "pin", Label: "Pin", Type: plugin.FieldText},
			{Key: "token", Label: "Token", Type: plugin.FieldPassword, Secret: true},
		}}}},
	}
}

func (pinPlugin) Routes() []plugin.Route { return nil }

func (pinPlugin) Connect(_ context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return pinSession{pin: cfg.String("pin")}, nil
}

type pinSession struct{ pin string }

func (s pinSession) HealthCheck(context.Context) error {
	if s.pin == servedFingerprint {
		return nil
	}
	return &plugin.UntrustedError{Challenge: plugin.TrustChallenge{
		Field: "pin", Value: servedFingerprint, Kind: "certificate", Subject: "CN=test", Mismatch: s.pin != "",
	}}
}

func (pinSession) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}
func (pinSession) Close() error { return nil }

func newTrustHarness(t *testing.T) *harness {
	h := newHarness(t, func(d *server.Deps) { d.Plugins.MustRegister(pinPlugin{}) })
	_ = h.store.Connections.Create(context.Background(), &models.Connection{
		ID: "c-pin", Name: "pin", Protocol: "pinned", OwnerID: "op", Transport: "direct",
	})
	return h
}

type sessionBody struct {
	State string                 `json:"state"`
	Trust *plugin.TrustChallenge `json:"trust"`
}

func keepalive(t *testing.T, h *harness, user string) sessionBody {
	t.Helper()
	resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session", user, nil)
	var body sessionBody
	if err := json.Unmarshal(resp.Body, &body); err != nil {
		t.Fatalf("decode session: %v (%s)", err, resp.Body)
	}
	return body
}

func TestUntrustedServerReturnsTrustChallengeAndPinUnlocksConnect(t *testing.T) {
	h := newTrustHarness(t)

	first := keepalive(t, h, "op")
	if first.State != "error" || first.Trust == nil || first.Trust.Value != servedFingerprint || first.Trust.Field != "pin" {
		t.Fatalf("first connect = %+v, want an error carrying the trust challenge", first)
	}

	resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session/trust", "op", strings.NewReader(`{"value":"`+servedFingerprint+`"}`))
	if resp.Status != http.StatusOK {
		t.Fatalf("trust: status=%d body=%s", resp.Status, resp.Body)
	}
	conn, err := h.store.Connections.Get(context.Background(), "c-pin")
	if err != nil || conn.Config["pin"] != servedFingerprint {
		t.Fatalf("stored pin = %v (%v)", conn.Config["pin"], err)
	}

	if again := keepalive(t, h, "op"); again.State != "connected" || again.Trust != nil {
		t.Fatalf("connect after trusting = %+v, want connected", again)
	}
}

func TestTrustRejectsValueTheUserDidNotSee(t *testing.T) {
	h := newTrustHarness(t)
	keepalive(t, h, "op")
	resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session/trust", "op", strings.NewReader(`{"value":"SHA256:EVIL"}`))
	if resp.Status != http.StatusConflict {
		t.Fatalf("trust with a stale value: status=%d body=%s, want 409", resp.Status, resp.Body)
	}
	if conn, _ := h.store.Connections.Get(context.Background(), "c-pin"); conn.Config["pin"] != nil {
		t.Fatalf("pin stored despite conflict: %v", conn.Config["pin"])
	}
}

func TestTrustRequiresPendingChallenge(t *testing.T) {
	h := newTrustHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session/trust", "op", strings.NewReader(`{"value":"`+servedFingerprint+`"}`))
	if resp.Status != http.StatusConflict {
		t.Fatalf("trust without a challenge: status=%d, want 409", resp.Status)
	}
}

func TestTrustRequiresConnectionAdmin(t *testing.T) {
	h := newTrustHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session/trust", "op2", strings.NewReader(`{"value":"`+servedFingerprint+`"}`))
	if resp.Status != http.StatusForbidden && resp.Status != http.StatusNotFound {
		t.Fatalf("trust by a non-owner: status=%d, want 403", resp.Status)
	}
}
