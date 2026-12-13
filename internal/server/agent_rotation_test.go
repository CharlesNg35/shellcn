package server_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/transport"
)

func TestNewAgentEnrollmentCutsOffTheOldAgent(t *testing.T) {
	h := newHarness(t)
	enroll := func() string {
		resp := h.do(t, http.MethodPost, "/api/connections/c-op/agent/enrollments", "op", nil)
		if resp.Status != http.StatusCreated {
			t.Fatalf("create enrollment: want 201, got %d (%s)", resp.Status, resp.Body)
		}
		return extractAgentToken(t, resp.Body)
	}
	oldToken := enroll()
	old := dialAgentTunnel(t, h, oldToken, "old")
	defer old.close()
	waitForCurrentTunnel(t, h, "c-op", "old")

	fresh := dialAgentTunnel(t, h, enroll(), "new")
	defer fresh.close()
	waitForCurrentTunnel(t, h, "c-op", "new")

	select {
	case <-old.sess.CloseChan():
	case <-time.After(2 * time.Second):
		t.Fatal("the old agent's tunnel stayed open after a new enrollment replaced it")
	}

	if resp := agentHello(t, h, oldToken); resp.OK || resp.Retryable {
		t.Fatalf("old token after rotation: %+v; want a final rejection", resp)
	}
}

// A tunnel learns its enrollment was revoked from the store, as one held by
// another gateway must, and closes itself.
func TestAgentTunnelClosesWhenItsEnrollmentIsRevokedElsewhere(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.AgentRevocationCheck = 50 * time.Millisecond })
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/agent/enrollments", "op", nil)
	if resp.Status != http.StatusCreated {
		t.Fatalf("create enrollment: want 201, got %d (%s)", resp.Status, resp.Body)
	}
	agent := dialAgentTunnel(t, h, extractAgentToken(t, resp.Body), "agent")
	defer agent.close()
	waitForCurrentTunnel(t, h, "c-op", "agent")

	enrollments, err := h.store.Enrollments.ListByConnection(context.Background(), "c-op")
	if err != nil || len(enrollments) != 1 {
		t.Fatalf("enrollments = %v, %v", enrollments, err)
	}
	if err := h.store.Enrollments.UpdateStatus(context.Background(), enrollments[0].ID, models.EnrollmentRevoked); err != nil {
		t.Fatal(err)
	}
	select {
	case <-agent.sess.CloseChan():
	case <-time.After(5 * time.Second):
		t.Fatal("the tunnel stayed open after its enrollment was revoked in the store")
	}
}

func TestAgentStateShowsTheReportedAgentVersion(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/agent/enrollments", "op", nil)
	if resp.Status != http.StatusCreated {
		t.Fatalf("create enrollment: want 201, got %d (%s)", resp.Status, resp.Body)
	}
	token := extractAgentToken(t, resp.Body)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, hr, err := websocket.Dial(ctx, h.wsURL("/api/agent/connect"), nil)
	if hr != nil && hr.Body != nil {
		_ = hr.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	if err := wsjson.Write(ctx, c, transport.AgentHello{Token: token, Version: "v9.8.7"}); err != nil {
		t.Fatalf("hello: %v", err)
	}
	var ok transport.AgentConnectResponse
	if err := wsjson.Read(ctx, c, &ok); err != nil || !ok.OK {
		t.Fatalf("handshake: %+v %v", ok, err)
	}
	state := h.do(t, http.MethodGet, "/api/connections/c-op/agent/state", "op", nil)
	if !strings.Contains(string(state.Body), `"agentVersion":"v9.8.7"`) {
		t.Fatalf("agent state = %s; want the version the agent reported", state.Body)
	}
}

func agentHello(t *testing.T, h *harness, token string) transport.AgentConnectResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, h.wsURL("/api/agent/connect"), nil)
	if resp != nil && resp.Body != nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial agent connect: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	if err := wsjson.Write(ctx, c, transport.AgentHello{Token: token}); err != nil {
		t.Fatalf("write hello: %v", err)
	}
	var out transport.AgentConnectResponse
	if err := wsjson.Read(ctx, c, &out); err != nil {
		t.Fatalf("read response: %v", err)
	}
	return out
}
