package kubernetes

import (
	"context"
	"io"
	"strings"
	"testing"

	"k8s.io/client-go/tools/remotecommand"
)

type stdinExecutor struct{ got chan []byte }

func (f stdinExecutor) Stream(options remotecommand.StreamOptions) error {
	return f.StreamWithContext(context.Background(), options)
}

func (f stdinExecutor) StreamWithContext(_ context.Context, options remotecommand.StreamOptions) error {
	data, err := io.ReadAll(options.Stdin)
	f.got <- data
	return err
}

func TestStreamExecForwardsLoneNULAndSkipsControlFrames(t *testing.T) {
	// MultiReader yields one segment per Read, like separate WebSocket frames.
	frames := io.MultiReader(
		strings.NewReader("\x00"),
		strings.NewReader("\x00{\"type\":\"resize\",\"cols\":90,\"rows\":30}"),
	)
	cc := &captureClient{ctx: context.Background(), in: frames}
	exec := stdinExecutor{got: make(chan []byte, 1)}
	if err := streamExec(cc, exec, true, 0, 0); err != nil {
		t.Fatalf("streamExec: %v", err)
	}
	if got := <-exec.got; string(got) != "\x00" {
		t.Fatalf("stdin = %q, want only the NUL keystroke", got)
	}
}

func TestTermSizeQueueKeepsNewestSize(t *testing.T) {
	q := &termSizeQueue{ch: make(chan remotecommand.TerminalSize, 2)}
	for i := 1; i <= 5; i++ {
		q.push(i*10, i)
	}
	var last *remotecommand.TerminalSize
	for len(q.ch) > 0 {
		last = q.Next()
	}
	if last == nil || last.Width != 50 || last.Height != 5 {
		t.Fatalf("last size = %+v, want 50x5", last)
	}
}
