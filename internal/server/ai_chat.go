package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/ai"
	"github.com/charlesng35/shellcn/internal/ai/engine"
	"github.com/charlesng35/shellcn/internal/ai/tools"
	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const aiChatRouteID = "ai.chat"

var aiAccessRoute = plugin.Route{ID: aiChatRouteID, Permission: "connection.ai", Risk: plugin.RiskSafe, AuditEvent: aiChatRouteID}

func connectionAIMode(conn models.Connection) models.AIMode {
	if conn.AIMode == "" {
		return models.AIModeReadOnly
	}
	return conn.AIMode
}

type aiTurnRegistry struct {
	mu    sync.Mutex
	turns map[string]*aiTurn
}

type aiTurn struct {
	id        string
	userID    string
	connID    string
	cancel    context.CancelFunc
	confirmer *aiTurnConfirmer
}

func newAITurnRegistry() *aiTurnRegistry {
	return &aiTurnRegistry{turns: map[string]*aiTurn{}}
}

func (r *aiTurnRegistry) add(turn *aiTurn) {
	r.mu.Lock()
	r.turns[turn.id] = turn
	r.mu.Unlock()
}

func (r *aiTurnRegistry) remove(turnID string) {
	r.mu.Lock()
	delete(r.turns, turnID)
	r.mu.Unlock()
}

func (r *aiTurnRegistry) control(userID, connID, turnID string, req aiTurnControlRequest) error {
	r.mu.Lock()
	turn := r.turns[turnID]
	r.mu.Unlock()
	if turn == nil || turn.userID != userID || turn.connID != connID {
		return plugin.ErrNotFound
	}
	switch req.Type {
	case "stop":
		turn.cancel()
		return nil
	case "confirm":
		turn.confirmer.deliver(req.ToolID, tools.Approval{Approved: true, Typed: req.Phrase})
		return nil
	case "reject":
		turn.confirmer.deliver(req.ToolID, tools.Approval{})
		return nil
	default:
		return plugin.ErrInvalidInput
	}
}

type aiTurnConfirmer struct {
	turnID    string
	emit      func(any) bool
	mu        sync.Mutex
	decisions map[string]chan tools.Approval
}

func newAITurnConfirmer(turnID string, emit func(any) bool) *aiTurnConfirmer {
	return &aiTurnConfirmer{turnID: turnID, emit: emit, decisions: map[string]chan tools.Approval{}}
}

func (cf *aiTurnConfirmer) Confirm(ctx context.Context, req tools.ConfirmRequest) (tools.Approval, error) {
	ch := make(chan tools.Approval, 1)
	cf.mu.Lock()
	cf.decisions[req.ToolCallID] = ch
	cf.mu.Unlock()
	defer func() {
		cf.mu.Lock()
		delete(cf.decisions, req.ToolCallID)
		cf.mu.Unlock()
	}()

	if !cf.emit(aiConfirmFrame{
		Type: "needs_confirmation", TurnID: cf.turnID,
		ToolID: req.ToolCallID, ToolName: req.ToolName,
		RouteID: req.RouteID, Risk: string(req.Risk), Destructive: req.Destructive,
		Critical: req.Critical, Target: req.Target,
		Params: req.Params, Body: req.Body,
	}) {
		return tools.Approval{}, context.Canceled
	}
	select {
	case answer := <-ch:
		return answer, nil
	case <-ctx.Done():
		return tools.Approval{}, ctx.Err()
	}
}

func (cf *aiTurnConfirmer) deliver(toolID string, answer tools.Approval) {
	cf.mu.Lock()
	ch := cf.decisions[toolID]
	cf.mu.Unlock()
	if ch != nil {
		select {
		case ch <- answer:
		default:
		}
	}
}

type aiTurnRequest struct {
	Content          string             `json:"content"`
	ProviderID       string             `json:"providerId"`
	ConversationID   string             `json:"conversationId"`
	WorkspaceContext aiWorkspaceContext `json:"workspaceContext"`
	// Regenerate answers the conversation's last prompt again in place of
	// its previous answer; Content is then ignored.
	Regenerate bool `json:"regenerate"`
}

func (r aiTurnRequest) valid() bool {
	if r.Regenerate {
		return r.ConversationID != ""
	}
	return strings.TrimSpace(r.Content) != ""
}

type aiWorkspaceContext struct {
	Query string `json:"query"`
}

type aiTurnControlRequest struct {
	Type   string `json:"type"`
	ToolID string `json:"toolId"`
	// Phrase is what the user typed to approve a critical tool call.
	Phrase string `json:"phrase,omitempty"`
}

type aiTurnFrame struct {
	Type   string `json:"type"`
	TurnID string `json:"turnId"`
}

// aiTurnHeartbeat keeps a turn's stream visibly alive while the model or a tool
// is silent, so the client watchdog only trips on a dead connection.
var aiTurnHeartbeat = 15 * time.Second

type aiPingFrame struct {
	Type string `json:"type"`
}

// startAITurnHeartbeat writes a ping frame every interval until ctx ends or the
// returned stop runs; stop waits for the writer so nothing is written after the
// handler returns.
func startAITurnHeartbeat(ctx context.Context, interval time.Duration, write func(any) bool) (stop func()) {
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				if !write(aiPingFrame{Type: "ping"}) {
					return
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(done) })
		<-exited
	}
}

type aiMetaFrame struct {
	Type           string `json:"type"`
	ConversationID string `json:"conversationId"`
	Title          string `json:"title,omitempty"`
}

type aiConfirmFrame struct {
	Type        string            `json:"type"`
	TurnID      string            `json:"turnId"`
	ToolID      string            `json:"toolId"`
	ToolName    string            `json:"toolName"`
	RouteID     string            `json:"routeId"`
	Risk        string            `json:"risk"`
	Destructive bool              `json:"destructive"`
	Critical    bool              `json:"critical,omitempty"`
	Target      string            `json:"target,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
	Body        map[string]any    `json:"body,omitempty"`
}

func (s *Server) recentAuditLines(ctx context.Context, userID, connID string) []string {
	rows, err := s.deps.Store.Audit.List(ctx, store.AuditFilter{UserID: userID, ConnectionID: connID, Limit: 8})
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Event == aiChatRouteID {
			continue
		}
		line := string(r.Result) + " " + r.Event
		// A denial's error is the client message it was answered with; a
		// failure's is the internal text a ref stands for, so the prompt (and
		// the model provider) gets only that ref.
		switch {
		case r.Result == models.AuditDenied && r.Error != "":
			line += ": " + r.Error
		case r.Result == models.AuditError && r.Params["ref"] != "":
			line += " (ref " + r.Params["ref"] + ")"
		}
		out = append(out, line)
	}
	return out
}

func (s *Server) handleAITurn(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if err := s.authorize(ctx, user, conn, aiAccessRoute); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if connectionAIMode(conn) == models.AIModeDisabled || !s.chat.Configured(ctx, user.ID) {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}

	var req aiTurnRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.valid() {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, s.deps.Logger, errors.New("streaming response unsupported"))
		return
	}

	turnID := uuid.NewString()
	turnCtx, cancel := context.WithCancel(ctx)
	enc := json.NewEncoder(w)
	// Turn events and confirmation prompts are written from different goroutines.
	var writeMu sync.Mutex
	writeFrame := func(frame any) bool {
		writeMu.Lock()
		defer writeMu.Unlock()
		if err := enc.Encode(frame); err != nil {
			cancel()
			return false
		}
		flusher.Flush()
		return true
	}
	confirmer := newAITurnConfirmer(turnID, writeFrame)
	s.aiTurns.add(&aiTurn{id: turnID, userID: user.ID, connID: conn.ID, cancel: cancel, confirmer: confirmer})
	defer func() {
		cancel()
		s.aiTurns.remove(turnID)
	}()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-ShellCN-AI-Turn-ID", turnID)
	if !writeFrame(aiTurnFrame{Type: "turn", TurnID: turnID}) {
		return
	}
	stopHeartbeat := startAITurnHeartbeat(turnCtx, aiTurnHeartbeat, writeFrame)
	defer stopHeartbeat()

	convID, ok := s.prepareAITurn(turnCtx, user, conn, req, writeFrame)
	if !ok {
		return
	}
	in := ai.RunInput{
		User: user, ConnID: conn.ID, Protocol: conn.Protocol,
		ConnectionTitle: conn.Name, AIMode: connectionAIMode(conn),
		AllowDestructive: conn.AIAllowDestructive,
		AutoApprove:      conn.AIAutoApprove,
		Scope:            ai.Scope{ProviderID: req.ProviderID},
		ConversationID:   convID,
		UserMessage:      req.Content,
		Regenerate:       req.Regenerate,
		WorkspaceQuery:   cleanWorkspaceQuery(req.WorkspaceContext.Query),
		RecentOps:        s.recentAuditLines(turnCtx, user.ID, conn.ID),
		Confirm:          confirmer,
	}
	if err := s.chat.Run(audit.WithSource(turnCtx, audit.SourceAI, turnID), in, func(ev engine.StreamEvent) {
		if ev.Type == engine.EventError && ev.Detail != "" {
			s.deps.Logger.Warn("ai provider error", "connection", conn.ID, "turn", turnID, "detail", ev.Detail)
		}
		writeFrame(ev)
	}); err != nil {
		writeFrame(engine.StreamEvent{Type: engine.EventError, Err: err.Error()})
		writeFrame(engine.StreamEvent{Type: engine.EventDone})
		return
	}
	if turnCtx.Err() == nil {
		if cv, err := s.chat.Conversations().Get(turnCtx, user.ID, convID); err == nil {
			writeFrame(aiMetaFrame{Type: "conversation", ConversationID: cv.ID, Title: cv.Title})
		}
	}
}

func cleanWorkspaceQuery(query string) string {
	query = strings.TrimSpace(query)
	if query == "" {
		return ""
	}
	query = strings.ReplaceAll(query, "\r", "")
	query = strings.ReplaceAll(query, "\n", "")
	if !strings.HasPrefix(query, "?") {
		query = "?" + strings.TrimLeft(query, "?")
	}
	const maxWorkspaceQueryBytes = 2048
	if len(query) > maxWorkspaceQueryBytes {
		query = query[:maxWorkspaceQueryBytes]
	}
	return query
}

// prepareAITurn resolves the conversation for a turn. The client's provider
// selection is authoritative; the conversation only records what it last ran with.
func (s *Server) prepareAITurn(ctx context.Context, user models.User, conn models.Connection, req aiTurnRequest, emit func(any) bool) (string, bool) {
	fail := func(err error) (string, bool) {
		emit(engine.StreamEvent{Type: engine.EventError, Err: err.Error()})
		emit(engine.StreamEvent{Type: engine.EventDone})
		return "", false
	}

	model, err := s.aiConversationModel(ctx, user.ID, req.ProviderID)
	if err != nil {
		return fail(err)
	}
	if req.ConversationID == "" {
		cv, err := s.chat.Conversations().Create(ctx, user.ID, conn.ID, req.ProviderID, model)
		if err != nil {
			return fail(err)
		}
		emit(aiMetaFrame{Type: "conversation", ConversationID: cv.ID})
		return cv.ID, true
	}
	cv, err := s.chat.Conversations().Get(ctx, user.ID, req.ConversationID)
	if err != nil || cv.ConnectionID != conn.ID {
		return fail(plugin.ErrNotFound)
	}
	s.chat.Conversations().SetProvider(ctx, cv.ID, req.ProviderID, model)
	return cv.ID, true
}

func (s *Server) handleAITurnControl(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	var req aiTurnControlRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	err := s.aiTurns.control(user.ID, chi.URLParam(r, "id"), chi.URLParam(r, "turnID"), req)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// aiConversationModel resolves the model for a provider selection; "" is shared AI.
func (s *Server) aiConversationModel(ctx context.Context, userID, providerID string) (string, error) {
	if providerID == "" {
		return s.deps.AI.Global().Model, nil
	}
	return s.deps.AI.ProviderModel(ctx, userID, providerID)
}
