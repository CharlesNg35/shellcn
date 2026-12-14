package server

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/ai"
	aiconfig "github.com/charlesng35/shellcn/internal/ai/config"
	"github.com/charlesng35/shellcn/internal/ai/memory"
	"github.com/charlesng35/shellcn/internal/ai/modelreg"
	"github.com/charlesng35/shellcn/internal/ai/tools"
	"github.com/charlesng35/shellcn/internal/config"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestAITurnRegistryScopesControlsAndDeliversConfirmation(t *testing.T) {
	reg := newAITurnRegistry()
	emitted := make(chan aiConfirmFrame, 1)
	confirmer := newAITurnConfirmer("turn-1", func(frame any) bool {
		confirm, ok := frame.(aiConfirmFrame)
		if !ok {
			t.Fatalf("frame type = %T, want aiConfirmFrame", frame)
		}
		emitted <- confirm
		return true
	})

	cancelled := make(chan struct{})
	var once sync.Once
	reg.add(&aiTurn{
		id: "turn-1", userID: "user-1", connID: "conn-1",
		cancel:    func() { once.Do(func() { close(cancelled) }) },
		confirmer: confirmer,
	})
	defer reg.remove("turn-1")

	result := make(chan tools.Approval, 1)
	go func() {
		answer, err := confirmer.Confirm(context.Background(), tools.ConfirmRequest{
			ToolCallID: "tool-1",
			ToolName:   "delete_file",
		})
		if err != nil {
			t.Errorf("confirm returned error: %v", err)
		}
		result <- answer
	}()

	select {
	case frame := <-emitted:
		if frame.TurnID != "turn-1" || frame.ToolID != "tool-1" {
			t.Fatalf("confirm frame = %+v", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("confirmation frame was not emitted")
	}

	if err := reg.control("other-user", "conn-1", "turn-1", aiTurnControlRequest{Type: "confirm", ToolID: "tool-1"}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("wrong user control error = %v, want not found", err)
	}
	if err := reg.control("user-1", "conn-1", "turn-1", aiTurnControlRequest{Type: "confirm", ToolID: "tool-1", Phrase: "notes.txt"}); err != nil {
		t.Fatalf("confirm control failed: %v", err)
	}
	select {
	case answer := <-result:
		if !answer.Approved || answer.Typed != "notes.txt" {
			t.Fatalf("answer = %+v, want approved with the typed phrase", answer)
		}
	case <-time.After(time.Second):
		t.Fatal("confirmation decision was not delivered")
	}

	if err := reg.control("user-1", "conn-1", "turn-1", aiTurnControlRequest{Type: "stop"}); err != nil {
		t.Fatalf("stop control failed: %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("stop did not cancel the turn")
	}
}

func aiProviderServer(t *testing.T, global config.AIConfig) (*Server, *memory.Store, map[string]string) {
	t.Helper()
	key, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	vault, err := secrets.NewVault(key)
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	st := store.NewMemory()
	providers := aiconfig.New(st.AIProviders, vault, global)
	ids := map[string]string{}
	for name, model := range map[string]string{"A": "gpt-4o", "B": "gpt-4o-mini"} {
		p, err := providers.Create(context.Background(), "u1", aiconfig.Input{
			Kind: models.AIProviderOpenAI, Name: name, APIKey: "sk-" + name, Model: model,
		})
		if err != nil {
			t.Fatalf("create provider %s: %v", name, err)
		}
		ids[name] = p.ID
	}
	mem := memory.New(st.AIConversations, st.AIMessages)
	chat := ai.New(providers, providers.GlobalConfig(), nil, nil, mem, modelreg.New(modelreg.WithoutRegistryFetch()))
	return &Server{deps: Deps{Store: st, AI: providers}, chat: chat}, mem, ids
}

func TestPrepareAITurnUsesClientProviderSelection(t *testing.T) {
	ctx := context.Background()
	s, mem, ids := aiProviderServer(t, config.AIConfig{})
	conn := models.Connection{ID: "conn-1"}
	user := models.User{ID: "u1"}
	emit := func(any) bool { return true }

	conv, err := mem.Create(ctx, user.ID, conn.ID, ids["A"], "gpt-4o")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}

	convID, ok := s.prepareAITurn(ctx, user, conn, aiTurnRequest{
		ConversationID: conv.ID, ProviderID: ids["B"],
	}, emit)
	if !ok || convID != conv.ID {
		t.Fatalf("prepareAITurn = (%q, %v), want (%q, true)", convID, ok, conv.ID)
	}
	got, err := mem.Get(ctx, user.ID, conv.ID)
	if err != nil {
		t.Fatalf("get conversation: %v", err)
	}
	if got.ProviderID != ids["B"] || got.Model != "gpt-4o-mini" {
		t.Fatalf("conversation provider = (%q, %q), want (%q, %q)", got.ProviderID, got.Model, ids["B"], "gpt-4o-mini")
	}
}

func TestPrepareAITurnCreatesConversationWithSelectedProvider(t *testing.T) {
	ctx := context.Background()
	s, mem, ids := aiProviderServer(t, config.AIConfig{})
	user := models.User{ID: "u1"}

	convID, ok := s.prepareAITurn(ctx, user, models.Connection{ID: "conn-1"},
		aiTurnRequest{ProviderID: ids["B"]}, func(any) bool { return true })
	if !ok {
		t.Fatal("prepareAITurn failed for a new conversation")
	}
	got, err := mem.Get(ctx, user.ID, convID)
	if err != nil {
		t.Fatalf("get conversation: %v", err)
	}
	if got.ProviderID != ids["B"] || got.Model != "gpt-4o-mini" {
		t.Fatalf("conversation provider = (%q, %q), want (%q, %q)", got.ProviderID, got.Model, ids["B"], "gpt-4o-mini")
	}
}

func TestPrepareAITurnRejectsForeignConversation(t *testing.T) {
	ctx := context.Background()
	s, mem, ids := aiProviderServer(t, config.AIConfig{})
	conv, err := mem.Create(ctx, "u2", "conn-1", ids["A"], "gpt-4o")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	if _, ok := s.prepareAITurn(ctx, models.User{ID: "u1"}, models.Connection{ID: "conn-1"},
		aiTurnRequest{ConversationID: conv.ID, ProviderID: ids["B"]}, func(any) bool { return true }); ok {
		t.Fatal("prepareAITurn accepted another user's conversation")
	}
}

func TestPrepareAITurnHonoursSharedAISelection(t *testing.T) {
	ctx := context.Background()
	shared := config.AIConfig{Kind: "openai", Name: "Shared", APIKey: "sk-shared", Model: "gpt-shared"}
	s, mem, ids := aiProviderServer(t, shared)
	user := models.User{ID: "u1"}
	conn := models.Connection{ID: "conn-1"}

	conv, err := mem.Create(ctx, user.ID, conn.ID, ids["A"], "gpt-4o")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}

	// An empty provider id is the shared provider, not "unspecified".
	if _, ok := s.prepareAITurn(ctx, user, conn, aiTurnRequest{
		ConversationID: conv.ID, ProviderID: "",
	}, func(any) bool { return true }); !ok {
		t.Fatal("prepareAITurn rejected the shared provider")
	}
	got, err := mem.Get(ctx, user.ID, conv.ID)
	if err != nil {
		t.Fatalf("get conversation: %v", err)
	}
	if got.ProviderID != "" || got.Model != shared.Model {
		t.Fatalf("conversation provider = (%q, %q), want (%q, %q)", got.ProviderID, got.Model, "", shared.Model)
	}

	if _, ok := s.prepareAITurn(ctx, user, conn, aiTurnRequest{
		ConversationID: conv.ID, ProviderID: ids["A"],
	}, func(any) bool { return true }); !ok {
		t.Fatal("prepareAITurn rejected switching back to a user provider")
	}
	if got, err = mem.Get(ctx, user.ID, conv.ID); err != nil || got.ProviderID != ids["A"] || got.Model != "gpt-4o" {
		t.Fatalf("conversation provider = (%q, %q), err %v", got.ProviderID, got.Model, err)
	}
}

func TestSharedAIStatusMatchesChatResolution(t *testing.T) {
	shared := config.AIConfig{Kind: "openai", Name: "Shared", APIKey: "sk-shared", Model: "gpt-shared"}
	s, _, _ := aiProviderServer(t, shared)
	if g := s.deps.AI.Global(); !g.Configured || !g.Usable {
		t.Fatalf("shared status = %+v, want configured and usable", g)
	}
	if !s.chat.Configured(context.Background(), "nobody") {
		t.Fatal("chat reports no provider while shared AI is advertised as usable")
	}
}

func TestAITurnRequestValidation(t *testing.T) {
	cases := []struct {
		req  aiTurnRequest
		want bool
	}{
		{aiTurnRequest{Content: "hi"}, true},
		{aiTurnRequest{Content: "  "}, false},
		{aiTurnRequest{Regenerate: true, ConversationID: "cv"}, true},
		{aiTurnRequest{Regenerate: true}, false},
	}
	for _, tc := range cases {
		if got := tc.req.valid(); got != tc.want {
			t.Errorf("%+v.valid() = %v, want %v", tc.req, got, tc.want)
		}
	}
}
