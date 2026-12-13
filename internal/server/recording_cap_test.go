package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/recording"
	"github.com/charlesng35/shellcn/internal/server"
)

func TestDesktopRecordingStopsAtTheSizeCapWithoutAnError(t *testing.T) {
	blobs, err := recording.NewLocalBlobStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(d *server.Deps) {
		d.Recording = recording.NewEngine(recording.Options{Store: d.Store.Recordings, Blobs: blobs, MaxChunkedBytes: 10})
	})
	resp := h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"vnc","protocol":"tester","config":{"host":"h"},"recording":{"desktop":"manual"}}`))
	id := createConnID(t, resp)
	resp = h.do(t, http.MethodPost, "/api/connections/"+id+"/recordings/desktop", "op",
		strings.NewReader(`{"routeId":"tester.desk","format":"webm_canvas"}`))
	if resp.Status != http.StatusCreated {
		t.Fatalf("start desktop: %d (%s)", resp.Status, resp.Body)
	}
	recID := createConnID(t, resp)

	if r := h.do(t, http.MethodPost, "/api/recordings/"+recID+"/chunks?index=0", "op", strings.NewReader("chunk-a")); r.Status != http.StatusOK {
		t.Fatalf("chunk 0: %d (%s)", r.Status, r.Body)
	}
	r := h.do(t, http.MethodPost, "/api/recordings/"+recID+"/chunks?index=1", "op", strings.NewReader("chunk-b"))
	if r.Status != http.StatusOK || !strings.Contains(string(r.Body), `"capped":true`) {
		t.Fatalf("chunk past the cap: %d (%s), want 200 capped", r.Status, r.Body)
	}
	if r := h.do(t, http.MethodPost, "/api/recordings/"+recID+"/finalize", "op", nil); r.Status != http.StatusOK {
		t.Fatalf("finalize: %d (%s)", r.Status, r.Body)
	}
	stored, err := h.store.Recordings.Get(context.Background(), recID)
	if err != nil || !stored.Truncated || stored.Size != int64(len("chunk-a")) {
		t.Fatalf("stored recording: %+v %v", stored, err)
	}
	list := h.do(t, http.MethodGet, "/api/recordings", "op", nil)
	if !strings.Contains(string(list.Body), `"truncated":true`) {
		t.Fatalf("listed recording lost the truncated mark: %s", list.Body)
	}
}
