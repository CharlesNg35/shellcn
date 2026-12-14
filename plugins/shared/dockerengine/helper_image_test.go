package dockerengine

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type helperDaemon struct {
	present  bool
	pullFail bool
	pullHang bool
	mu       sync.Mutex
	pulls    []string
}

func (d *helperDaemon) session(t *testing.T) *Session {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := dockerAPIPath(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case p == "/_ping":
			w.Header().Set("Api-Version", "1.54")
			_, _ = w.Write([]byte("OK"))
		case r.Method == http.MethodGet && strings.HasPrefix(p, "/images/") && strings.HasSuffix(p, "/json"):
			if !d.present {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"No such image: busybox:latest"}`))
				return
			}
			_, _ = w.Write([]byte(`{"Id":"sha256:bb"}`))
		case r.Method == http.MethodPost && p == "/images/create":
			d.mu.Lock()
			d.pulls = append(d.pulls, r.URL.Query().Get("fromImage")+":"+r.URL.Query().Get("tag"))
			d.mu.Unlock()
			if d.pullHang {
				<-r.Context().Done()
				return
			}
			if d.pullFail {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"registry unreachable"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"Downloaded newer image for busybox:latest"}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	cli, err := dockerclient.New(
		dockerclient.WithHost("http://docker"),
		dockerclient.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return &Session{cli: cli}
}

func TestVolumeBackupHelperImageIsPulledWhenMissing(t *testing.T) {
	ctx := context.Background()

	missing := &helperDaemon{}
	if err := missing.session(t).ensureHelperImage(ctx, volumeHelperImage, volumeBackupUse); err != nil {
		t.Fatal(err)
	}
	if strings.Join(missing.pulls, ",") != "docker.io/library/busybox:latest" {
		t.Fatalf("pulls = %v, want busybox:latest once", missing.pulls)
	}

	present := &helperDaemon{present: true}
	if err := present.session(t).ensureHelperImage(ctx, volumeHelperImage, volumeBackupUse); err != nil {
		t.Fatal(err)
	}
	if len(present.pulls) != 0 {
		t.Fatalf("pulled %v although the image is present", present.pulls)
	}

	offline := &helperDaemon{pullFail: true}
	err := offline.session(t).ensureHelperImage(ctx, volumeHelperImage, volumeBackupUse)
	if !errors.Is(err, plugin.ErrUnavailable) || !strings.Contains(err.Error(), "pull or load busybox:latest on the host") {
		t.Fatalf("err = %v, want an actionable unavailable error", err)
	}
}

func TestVolumeBackupHelperPullIsBounded(t *testing.T) {
	prev := helperPullTimeout
	helperPullTimeout = 50 * time.Millisecond
	t.Cleanup(func() { helperPullTimeout = prev })

	stalled := &helperDaemon{pullHang: true}
	start := time.Now()
	err := stalled.session(t).ensureHelperImage(context.Background(), volumeHelperImage, volumeBackupUse)
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("err = %v, want unavailable", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("a stalled pull held the request for %v", took)
	}
}
