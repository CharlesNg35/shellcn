package recording

import (
	"context"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func forcedDesktopEngine(t *testing.T, grace time.Duration) (*Engine, StreamInfo) {
	t.Helper()
	blobs, err := NewLocalBlobStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(Options{Store: store.NewMemory().Recordings, Blobs: blobs, CaptureGrace: grace})
	info := desktopInfo()
	info.Connection.Recording = map[string]string{"desktop": string(plugin.PolicyAuto)}
	return e, info
}

func closedWithin(c *fakeClient, d time.Duration) bool {
	select {
	case <-c.ctx.Done():
		return true
	case <-time.After(d):
		return false
	}
}

func TestForcedDesktopStreamClosesWithoutRecordingUploads(t *testing.T) {
	e, info := forcedDesktopEngine(t, 50*time.Millisecond)
	client := newFakeClient()
	_, finish, err := e.Wrap(context.Background(), client, info)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	if !closedWithin(client, 2*time.Second) {
		t.Fatal("forced desktop stream stayed open without a recording")
	}
}

func TestForcedDesktopStreamStaysOpenWhileUploading(t *testing.T) {
	e, info := forcedDesktopEngine(t, 150*time.Millisecond)
	ctx := context.Background()
	client := newFakeClient()
	_, finish, err := e.Wrap(ctx, client, info)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	rec, err := e.BeginChunked(ctx, info, plugin.FormatWebMCanvas)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if err := e.AppendChunk(ctx, rec.ID, info.User.ID, i, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if closedWithin(client, 40*time.Millisecond) {
			t.Fatalf("stream closed while chunks were arriving (chunk %d)", i)
		}
	}
	if err := e.AbortChunked(ctx, rec.ID, info.User.ID); err != nil {
		t.Fatal(err)
	}
	if !closedWithin(client, 2*time.Second) {
		t.Fatal("stream stayed open after the required recording stopped")
	}
}

func TestForcedDesktopIgnoresRecordingOfAnotherStream(t *testing.T) {
	e, info := forcedDesktopEngine(t, 50*time.Millisecond)
	ctx := context.Background()
	client := newFakeClient()
	_, finish, err := e.Wrap(ctx, client, info)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	other := info
	other.Connection.ID = "c2"
	rec, err := e.BeginChunked(ctx, other, plugin.FormatWebMCanvas)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				_ = e.AppendChunk(ctx, rec.ID, other.User.ID, i, []byte("x"))
			}
		}
	}()
	if !closedWithin(client, 2*time.Second) {
		t.Fatal("a recording of another connection kept the stream open")
	}
}

func TestManualDesktopStreamIsNotEnforced(t *testing.T) {
	e, info := forcedDesktopEngine(t, 20*time.Millisecond)
	info.Connection.Recording = map[string]string{"desktop": string(plugin.PolicyManual)}
	client := newFakeClient()
	_, finish, err := e.Wrap(context.Background(), client, info)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	if closedWithin(client, 200*time.Millisecond) {
		t.Fatal("manual recording policy closed the stream")
	}
}
