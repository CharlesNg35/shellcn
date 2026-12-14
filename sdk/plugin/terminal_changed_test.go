package plugin_test

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestChangedWritesAnEmptyChangedFrame(t *testing.T) {
	client := newPromptClient()
	t.Cleanup(client.cancel)
	if err := plugin.NewTerminalBridge(client, nil).Changed(); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if got := string(client.out); got != "\x1b]7788;\x07" {
		t.Fatalf("frame = %q", got)
	}
}
