package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/store"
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
			{Key: "pin", Label: "Pin", Type: plugin.FieldText, Pin: true, Validators: []plugin.Validator{
				{Type: plugin.ValidatorRegex, Value: "^SHA256:[A-F0-9:]+$", Message: "must be a SHA256 fingerprint"},
			}},
			{Key: "host", Label: "Host", Type: plugin.FieldText},
			{Key: "challenge_field", Label: "Challenge field", Type: plugin.FieldText},
			{Key: "challenge_value", Label: "Challenge value", Type: plugin.FieldText},
			{Key: "challenge_expected", Label: "Challenge expected", Type: plugin.FieldText},
			{Key: "token", Label: "Token", Type: plugin.FieldPassword, Secret: true},
		}}}},
	}
}

func (pinPlugin) Routes() []plugin.Route { return nil }

func (pinPlugin) Connect(_ context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	s := pinSession{
		pin: cfg.String("pin"), field: cfg.String("challenge_field"),
		value: cfg.String("challenge_value"), expected: cfg.String("challenge_expected"),
	}
	if s.field == "" {
		s.field = "pin"
	}
	if s.value == "" {
		s.value = servedFingerprint
	}
	return s, nil
}

// pinSession challenges for value in field until pin holds it; field and
// value are configurable so tests can model a plugin that targets the wrong
// field or offers a malformed identity.
type pinSession struct{ pin, field, value, expected string }

func (s pinSession) HealthCheck(context.Context) error {
	if s.pin == s.value {
		return nil
	}
	return &plugin.UntrustedError{Challenge: plugin.TrustChallenge{
		Field: s.field, Value: s.value, Kind: "certificate", Subject: "CN=test",
		Mismatch: s.pin != "", Expected: s.expected,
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
	Cause string                 `json:"cause"`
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

func TestTrustOnlyWritesDeclaredPinsThroughTheirValidators(t *testing.T) {
	cases := map[string]map[string]any{
		"a field that is not a pin": {"challenge_field": "host", "challenge_value": "evil.example"},
		"a malformed identity":      {"challenge_value": "not-a-fingerprint"},
	}
	for name, config := range cases {
		t.Run(name, func(t *testing.T) {
			h := newTrustHarness(t)
			conn, _ := h.store.Connections.Get(context.Background(), "c-pin")
			conn.Config = config
			if err := h.store.Connections.Update(context.Background(), &conn); err != nil {
				t.Fatal(err)
			}
			challenge := keepalive(t, h, "op").Trust
			if challenge == nil {
				t.Fatal("no trust challenge")
			}
			resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session/trust", "op", strings.NewReader(`{"value":"`+challenge.Value+`"}`))
			if resp.Status != http.StatusBadRequest {
				t.Fatalf("trust: status=%d body=%s, want 400", resp.Status, resp.Body)
			}
			stored, _ := h.store.Connections.Get(context.Background(), "c-pin")
			if stored.Config["host"] != config["host"] || stored.Config["pin"] != nil {
				t.Fatalf("config changed: %v", stored.Config)
			}
		})
	}
}

func TestTrustAuditLogsFingerprintsNeverKeyMaterial(t *testing.T) {
	const rawKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHtexamplekeymaterialexamplekeymaterial12"
	const oldPrint = "SHA256:nThbg6kXUpJWGl7E1IGOCspRomTxdCARLviKw6E5SY8"
	presented := "SHA256:" + strings.Repeat("AB:", 31) + "CD"
	sum := sha256.Sum256([]byte(rawKey))
	digest := "sha256:" + hex.EncodeToString(sum[:])

	for name, tc := range map[string]struct{ expected, previous string }{
		"the plugin's fingerprint of the old pin":      {expected: oldPrint, previous: oldPrint},
		"a raw stored key the plugin did not describe": {previous: digest},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, func(d *server.Deps) { d.Plugins.MustRegister(pinPlugin{}) })
			_ = h.store.Connections.Create(context.Background(), &models.Connection{
				ID: "c-pin", Name: "pin", Protocol: "pinned", OwnerID: "op", Transport: "direct",
				Config: map[string]any{"pin": rawKey, "challenge_value": presented, "challenge_expected": tc.expected},
			})
			if got := keepalive(t, h, "op"); got.Trust == nil || !got.Trust.Mismatch {
				t.Fatalf("connect = %+v, want a mismatch challenge", got)
			}
			resp := h.do(t, http.MethodPost, "/api/connections/c-pin/session/trust", "op", strings.NewReader(`{"value":"`+presented+`"}`))
			if resp.Status != http.StatusOK {
				t.Fatalf("trust: status=%d body=%s", resp.Status, resp.Body)
			}
			rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "connection.trust"})
			if err != nil || len(rows) != 1 {
				t.Fatalf("audit rows = %d (%v)", len(rows), err)
			}
			p := rows[0].Params
			if p["previous"] != tc.previous || p["new"] != presented || p["field"] != "pin" {
				t.Fatalf("audit params = %#v", p)
			}
			for _, v := range p {
				if strings.Contains(v, "AAAAC3") {
					t.Fatalf("audit params carry key material: %#v", p)
				}
			}
		})
	}
}

func TestChangedIdentityIsRecordedAsItsOwnHealthCause(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.Plugins.MustRegister(pinPlugin{}) })
	_ = h.store.Connections.Create(context.Background(), &models.Connection{
		ID: "c-pin", Name: "pin", Protocol: "pinned", OwnerID: "op", Transport: "direct",
		Config: map[string]any{"pin": "SHA256:old", "challenge_value": servedFingerprint},
	})
	if got := keepalive(t, h, "op"); got.Trust == nil || !got.Trust.Mismatch || got.Cause != "untrusted" {
		t.Fatalf("connect = %+v, want an untrusted mismatch", got)
	}
	placements, err := h.store.ConnectionPlacements.ListByUser(context.Background(), "op")
	if err != nil || len(placements) != 1 {
		t.Fatalf("placements = %+v (%v)", placements, err)
	}
	if p := placements[0]; p.Health != "error" || p.HealthCause != "identity_changed" {
		t.Fatalf("health = %q/%q, want error/identity_changed", p.Health, p.HealthCause)
	}
}
