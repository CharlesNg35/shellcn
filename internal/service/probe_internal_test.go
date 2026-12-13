package service

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestAProbeNeedingAnOfflineAgentSaysWhatToDo(t *testing.T) {
	err := agentOfflineForProbe(fmt.Errorf("%w: session shutdown", plugin.ErrAgentUnavailable), "Pin roots")
	want := "The agent for this connection is offline. Start or enrol it, then use Pin roots again."
	if got := plugin.UserMessage(err); got != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
	if status, _ := plugin.HTTPStatusFor(err); status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", status)
	}
	other := errors.New("boom")
	if agentOfflineForProbe(other, "Pin roots") != other {
		t.Fatal("other errors must pass through")
	}
}
