package extplugin_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	goplugin "github.com/hashicorp/go-plugin"

	"github.com/charlesng35/shellcn/internal/extplugin"
	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type nopSession struct{}

func (nopSession) HealthCheck(context.Context) error { return nil }
func (nopSession) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}
func (nopSession) Close() error { return nil }

// detailPlugin is a real SDK plugin whose routes report audit detail, served
// over go-plugin's gRPC exactly as an external plugin binary is.
type detailPlugin struct{}

func (detailPlugin) Manifest() plugin.Manifest {
	m, _ := fixture()
	return m
}

func (detailPlugin) Routes() []plugin.Route {
	_, routes := fixture()
	list := routes[0]
	list.Handle = func(rc *plugin.RequestContext) (any, error) {
		rc.AuditDetail("target", "/srv/a.txt")
		rc.AuditDetail("previous", "0:0")
		return map[string]bool{"ok": true}, nil
	}
	fail := plugin.Route{
		ID: "demo.fail", Method: plugin.MethodPost, Path: "/fail",
		Permission: "demo.write", Risk: plugin.RiskDestructive, AuditEvent: "demo.fail",
		Handle: func(rc *plugin.RequestContext) (any, error) {
			rc.AuditDetail("target", "/srv/b.txt")
			return nil, plugin.ErrConflict
		},
	}
	return []plugin.Route{list, fail}
}

func (detailPlugin) Connect(context.Context, plugin.ConnectConfig) (plugin.Session, error) {
	return nopSession{}, nil
}

func servedPlugin(t *testing.T) plugin.Plugin {
	t.Helper()
	client, _ := goplugin.TestPluginGRPCConn(t, false, grpcplugin.Plugins(detailPlugin{}))
	t.Cleanup(func() { _ = client.Close() })
	raw, err := client.Dispense(grpcplugin.PluginName)
	if err != nil {
		t.Fatalf("dispense: %v", err)
	}
	p, err := extplugin.New(context.Background(), raw.(*grpcplugin.Client).Plugin)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return p
}

func TestExternalRouteAuditDetailReachesTheGateway(t *testing.T) {
	ctx := context.Background()
	p := servedPlugin(t)
	sess, err := p.Connect(ctx, plugin.ConnectConfig{ConnectionID: "c1", Transport: plugin.TransportDirect})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, sess, nil, nil, nil)
	if _, err := routeByID(p, "demo.list").Handle(rc); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if got := rc.AuditDetails(); got["target"] != "/srv/a.txt" || got["previous"] != "0:0" {
		t.Fatalf("detail after success = %v", got)
	}

	rc = plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, sess, nil, nil, []byte("{}"))
	_, err = routeByID(p, "demo.fail").Handle(rc)
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	if got := rc.AuditDetails(); got["target"] != "/srv/b.txt" {
		t.Fatalf("detail after failure = %v", got)
	}
}

// dirtyServer stands for a plugin that skips the SDK's cleaning.
type dirtyServer struct {
	stubServer
}

func (s *dirtyServer) Invoke(context.Context, *pluginv1.InvokeRequest) (*pluginv1.InvokeResponse, error) {
	detail := map[string]string{
		"target":  "/a\nevent=forged\u202e",
		"path":    "/etc/shadow",
		"bad key": "x",
		strings.Repeat("k", plugin.AuditDetailMaxKey+1): "x",
		"long": strings.Repeat("v", plugin.AuditDetailMaxValue+10),
	}
	for i := range plugin.AuditDetailMaxKeys + 5 {
		detail[fmt.Sprintf("z%02d", i)] = "x"
	}
	return &pluginv1.InvokeResponse{ResultJson: []byte("{}"), AuditDetail: detail}, nil
}

func TestGatewayCleansAndCapsExternalAuditDetail(t *testing.T) {
	ctx := context.Background()
	manifest, routes := fixture()
	bundle, _ := grpcplugin.EncodeManifest(manifest, routes)
	p, err := extplugin.New(ctx, dialStub(t, &dirtyServer{stubServer{manifest: bundle}}))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	sess, err := p.Connect(ctx, plugin.ConnectConfig{ConnectionID: "c1", Transport: plugin.TransportDirect})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	rc := plugin.NewRequestContext(ctx, plugin.User{}, sess, nil, nil, nil)
	if _, err := p.Routes()[0].Handle(rc); err != nil {
		t.Fatalf("handle: %v", err)
	}
	got := rc.AuditDetails()
	if got["target"] != "/aevent=forged" {
		t.Fatalf("target = %q, want control and format characters stripped", got["target"])
	}
	if _, ok := got["path"]; ok {
		t.Fatal("kept a reserved core audit key")
	}
	if _, ok := got["bad key"]; ok {
		t.Fatal("kept a key with a space")
	}
	if n := len([]rune(got["long"])); n != plugin.AuditDetailMaxValue+1 {
		t.Fatalf("long value has %d runes, want the cap plus an ellipsis", n)
	}
	if len(got) > plugin.AuditDetailMaxKeys {
		t.Fatalf("kept %d keys, want at most %d", len(got), plugin.AuditDetailMaxKeys)
	}
}
