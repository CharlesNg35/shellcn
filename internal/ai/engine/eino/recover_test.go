package eino

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/charlesng35/shellcn/internal/ai/engine"
)

// panickingModel stands in for a provider SDK that meets a response shape it
// did not expect.
type panickingModel struct{}

func (panickingModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected shape")
}

func (panickingModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	var chunks []*schema.Message
	_ = chunks[3]
	return nil, nil
}

func (m panickingModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

// The process outliving this test is the point: a panic in the turn's
// goroutine used to end the whole server. The client gets an error event.
func TestAPanicInTheProviderEndsTheTurnWithAnError(t *testing.T) {
	p := &Provider{cm: panickingModel{}, model: "m"}
	ch, err := p.Stream(context.Background(), engine.ChatRequest{Model: "m", Messages: []engine.Message{{Role: engine.RoleUser, Content: "hi"}}, MaxSteps: 1}, nil)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	var events []engine.StreamEvent
	for ev := range ch {
		events = append(events, ev)
	}
	if len(events) != 1 || events[0].Type != engine.EventError || events[0].Err != engine.InternalErrorText {
		t.Fatalf("events = %+v, want one internal error", events)
	}
}
