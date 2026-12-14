package plugin_test

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestFormIsOneGroup(t *testing.T) {
	f := plugin.Field{Key: "name", Label: "Name", Type: plugin.FieldText}
	s := plugin.Form("Index", f)
	if len(s.Groups) != 1 || s.Groups[0].Name != "Index" || len(s.Groups[0].Fields) != 1 || s.Groups[0].Fields[0].Key != "name" {
		t.Fatalf("Form = %+v", s)
	}
}

func TestLeafNodesOpenTheNamedResource(t *testing.T) {
	icon := plugin.Lucide("table")
	nodes := plugin.LeafNodes([]map[string]any{{"name": "users"}, {"name": 7}}, "table", "t:", icon)
	if len(nodes) != 2 {
		t.Fatalf("nodes = %+v", nodes)
	}
	n := nodes[0]
	if n.Key != "t:users" || n.Label != "users" || !n.Leaf || n.Icon != icon || n.Ref == nil || n.Ref.Kind != "table" || n.Ref.Name != "users" || n.Ref.UID != "users" {
		t.Fatalf("leaf = %+v", n)
	}
	if nodes[1].Label != "7" {
		t.Fatalf("a non-string name = %q", nodes[1].Label)
	}
}

func TestNoChannelsRefusesChannels(t *testing.T) {
	var s struct{ plugin.NoChannels }
	if _, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{}); !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("OpenChannel = %v", err)
	}
}

func TestRunningCancelsEverythingInFlight(t *testing.T) {
	var r plugin.Running[string]
	a, releaseA := r.BeginWith(context.Background(), 0, "q1")
	b, releaseB := r.BeginWith(context.Background(), time.Hour, "q2")
	_, releaseC := r.Begin(context.Background(), time.Hour)
	releaseC()
	if r.Len() != 2 {
		t.Fatalf("tracked = %d, want a released entry gone", r.Len())
	}
	if _, ok := a.Deadline(); ok {
		t.Fatal("no timeout must mean no deadline")
	}
	if _, ok := b.Deadline(); !ok {
		t.Fatal("a timeout must bound the context")
	}
	got := r.CancelAll()
	if len(got) != 2 || a.Err() == nil || b.Err() == nil || r.Len() != 0 {
		t.Fatalf("CancelAll = %v; a=%v b=%v len=%d", got, a.Err(), b.Err(), r.Len())
	}
	releaseA()
	releaseB()
}

type fakeSession struct {
	plugin.NoChannels
	name string
}

func (fakeSession) HealthCheck(context.Context) error { return nil }
func (fakeSession) Close() error                      { return nil }

func TestSessionReadResolvesThenReads(t *testing.T) {
	resolve := func(rc *plugin.RequestContext) (fakeSession, error) {
		return plugin.SessionAs[fakeSession](rc.Session, errors.New("no session"))
	}
	h := plugin.SessionRead(resolve, func(s fakeSession, _ context.Context) (string, error) { return "hello " + s.name, nil })
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, fakeSession{name: "db"}, nil, nil, nil)
	if got, err := h(rc); err != nil || got != "hello db" {
		t.Fatalf("read = %v, %v", got, err)
	}
	if _, err := h(plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)); err == nil {
		t.Fatal("a missing session must fail before reading")
	}
}

func TestSessionMetricsSamplesTheSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &frameClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{}, fakeSession{name: "db"}, nil, nil, nil)
	resolve := func(rc *plugin.RequestContext) (fakeSession, error) { return rc.Session.(fakeSession), nil }
	h := plugin.SessionMetrics(resolve, time.Millisecond, func(s fakeSession, _ context.Context) (map[string]any, error) {
		return map[string]any{"source": s.name}, nil
	})
	done := make(chan error, 1)
	go func() { done <- h(rc, client) }()
	deadline := time.Now().Add(3 * time.Second)
	for len(client.snapshot()) < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f := client.snapshot(); len(f) == 0 || f[0]["source"] != "db" {
		t.Fatalf("frames = %v", f)
	}
}

func staticApp() plugin.StaticApp {
	return plugin.StaticApp{
		Name: "sampleapp", Version: "0.1.0", Title: "Sample app", Description: "A browser app.",
		Icon: plugin.Lucide("app-window"), Category: plugin.CategoryDatabases,
		PanelLabel: "App", PanelIcon: plugin.Lucide("app-window"),
		Boot: []string{"boot.js"}, Assets: []string{"app.js", "boot.js", "lib/app.wasm"},
		Capabilities: plugin.WasmCapabilities{Fullscreen: true},
		AriaLabel:    "Sample app", Instructions: "Click the app to type into it.",
		Files: fstest.MapFS{
			"app.js":       {Data: []byte("start()")},
			"boot.js":      {Data: []byte("boot()")},
			"lib/app.wasm": {Data: []byte("\x00asm")},
			"secret.txt":   {Data: []byte("not an asset")},
		},
	}
}

func TestStaticAppIsAValidPluginServingOnlyItsAssets(t *testing.T) {
	app := staticApp()
	plugintest.ValidatePlugin(t, app)
	cfg, ok := app.Manifest().Tabs[0].Config.(plugin.WasmConfig)
	if !ok || cfg.Entry != "app.js" || len(cfg.Assets) != 3 || cfg.Assets[2].MIME != "application/wasm" {
		t.Fatalf("wasm config = %+v", app.Manifest().Tabs[0].Config)
	}
	handle := app.Routes()[0].Handle
	get := func(p string) (any, error) {
		return handle(plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, url.Values{"p.path": {p}}, nil))
	}
	out, err := get("lib/app.wasm")
	if err != nil {
		t.Fatal(err)
	}
	d := out.(*plugin.Download)
	body, _ := io.ReadAll(d.Body)
	if d.MIME != "application/wasm" || !d.Inline || string(body) != "\x00asm" {
		t.Fatalf("download = %+v %q", d, body)
	}
	for _, p := range []string{"secret.txt", "../app.js", "..", "", "missing.js"} {
		if _, err := get(p); !errors.Is(err, plugin.ErrNotFound) {
			t.Errorf("%q = %v, want not found", p, err)
		}
	}
	if err := app.Validate(); err != nil {
		t.Fatalf("Validate = %v", err)
	}
	again, _ := get("app.js")
	first, _ := get("boot.js")
	if !again.(*plugin.Download).ModTime.Equal(first.(*plugin.Download).ModTime) || again.(*plugin.Download).ModTime.IsZero() {
		t.Fatal("every asset must carry one fixed modification time")
	}
	fixed := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	app.ModTime = fixed
	pinned, err := app.Routes()[0].Handle(plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, url.Values{"p.path": {"app.js"}}, nil))
	if err != nil || !pinned.(*plugin.Download).ModTime.Equal(fixed) {
		t.Fatalf("a declared ModTime must be served: %v", err)
	}
	sess, err := app.Connect(context.Background(), plugin.ConnectConfig{})
	if err != nil || sess.HealthCheck(context.Background()) != nil {
		t.Fatalf("Connect = %v", err)
	}
	if _, err := sess.OpenChannel(context.Background(), plugin.ChannelRequest{}); !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("OpenChannel = %v", err)
	}
}

func TestRunningCancelsOneByValueAndEndsOnClose(t *testing.T) {
	var r plugin.Running[string]
	a, releaseA := r.BeginWith(context.Background(), time.Hour, "a")
	defer releaseA()
	b, releaseB := r.BeginWith(context.Background(), 0, "b")
	defer releaseB()
	if got := r.Cancel(func(v string) bool { return v == "a" }); len(got) != 1 || got[0] != "a" {
		t.Fatalf("Cancel = %v", got)
	}
	if !errors.Is(context.Cause(a), plugin.ErrCancelled) || b.Err() != nil {
		t.Fatalf("a = %v, b = %v", context.Cause(a), b.Err())
	}
	done := r.Done()
	if r.Closed() {
		t.Fatal("closed before Close")
	}
	if got := r.Close(); len(got) != 1 || got[0] != "b" {
		t.Fatalf("Close = %v", got)
	}
	<-done
	if !r.Closed() || !errors.Is(context.Cause(b), plugin.ErrCancelled) {
		t.Fatal("Close must cancel what runs")
	}
	late, releaseLate := r.Begin(context.Background(), time.Hour)
	defer releaseLate()
	if !errors.Is(context.Cause(late), plugin.ErrCancelled) || r.Len() != 0 {
		t.Fatal("work begun after Close must start cancelled and untracked")
	}
	timed, releaseTimed := (&plugin.Running[int]{}).Begin(context.Background(), time.Nanosecond)
	defer releaseTimed()
	<-timed.Done()
	if errors.Is(context.Cause(timed), plugin.ErrCancelled) {
		t.Fatal("a timeout is not a cancel")
	}
}

func TestStaticAppValidateNamesWhatIsMissing(t *testing.T) {
	app := staticApp()
	app.Entry = "main.js"
	app.Boot = append(app.Boot, "extra.js")
	app.Assets = append(app.Assets, "gone.js")
	err := app.Validate()
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("Validate = %v", err)
	}
	for _, want := range []string{`"main.js" is not in Assets`, `"extra.js" is not in Assets`, `asset "gone.js" is not in Files`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Validate = %v, want it to say %s", err, want)
		}
	}
}

func TestRunningCancelMatchMayCallBackIn(t *testing.T) {
	var r plugin.Running[string]
	_, release := r.BeginWith(context.Background(), 0, "a")
	defer release()
	done := make(chan []string, 1)
	go func() { done <- r.Cancel(func(string) bool { return r.Len() > 0 }) }()
	select {
	case got := <-done:
		if len(got) != 1 {
			t.Fatalf("Cancel = %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a match that calls back into Running deadlocked")
	}
}
