// Command boundaryplugin is an out-of-process plugin the gateway tests load
// through go-plugin to prove that every optional capability, typed error and
// stream contract behaves as it does for a built-in plugin.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	goplugin "github.com/hashicorp/go-plugin"

	"github.com/charlesng35/shellcn/sdk"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// protocol and name, when set at link time, serve an older wire protocol under
// another name so the gateway's refusal of incompatible plugins can be tested.
var (
	protocol string
	name     = "boundary"
)

// Fingerprint is the server identity the fake target presents.
const Fingerprint = "SHA256:boundary"

type boundary struct{}

func (boundary) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: name, Version: "1.0.0", Title: "Boundary",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Config: plugin.Schema{Groups: []plugin.Group{{Name: "Server", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true},
			{Key: "hold", Label: "Hold a target conn", Type: plugin.FieldToggle},
			{Key: "pin", Label: "Fingerprint", Type: plugin.FieldText, Pin: true, Probe: &plugin.FieldProbe{
				Label: "Fetch fingerprint", Requires: []string{"host"}, Target: []string{"host"},
			}},
		}}}},
		Tabs: []plugin.Panel{
			{
				Key: "items", Label: "Items", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "boundary.items"},
				Config: plugin.TableConfig{Columns: []plugin.Column{{Key: "name", Label: "Name"}}, ActionIDs: []string{"purge"}},
			},
			{Key: "logs", Label: "Logs", Type: plugin.PanelLogStream, Source: &plugin.DataSource{RouteID: "boundary.logs"}},
			{Key: "shell", Label: "Shell", Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "boundary.shell"}},
			{
				Key: "settings", Label: "Settings", Type: plugin.PanelForm, Source: &plugin.DataSource{RouteID: "boundary.config.form"},
				Config: plugin.FormPanelConfig{SubmitRouteID: "boundary.config.apply", SubmitLabel: "Apply"},
			},
			{
				Key: "health", Label: "Health", Type: plugin.PanelMetrics, Source: &plugin.DataSource{RouteID: "boundary.health", Method: plugin.MethodWS},
				Config: plugin.MetricsConfig{Gauges: []plugin.MetricGauge{
					{Key: "free", Label: "Free space", Unit: "%", WarnAt: plugin.Threshold(20), CriticalAt: plugin.Threshold(5), LowerIsWorse: true},
					{Key: "hits", Label: "Hit ratio", Unit: "%", WarnAt: plugin.Threshold(90), CriticalAt: plugin.Threshold(75), LowerIsWorse: true},
					{Key: "load", Label: "Load", Unit: "%", WarnAt: plugin.Threshold(70), CriticalAt: plugin.Threshold(90)},
				}},
			},
		},
		Actions: []plugin.Action{{
			ID: "purge", Label: "Purge keys", Icon: plugin.Lucide("trash-2"), RouteID: "boundary.purge", Confirm: true,
			Target: "${input.ids}", ConfirmPhrase: "${connection.name}",
			ConfirmText: "Delete ${input.ids} from ${connection.name}? This cannot be undone.",
		}},
		Streams: []plugin.Stream{
			{ID: "boundary.logs", Kind: plugin.StreamLogs, RouteID: "boundary.logs"},
			{ID: "boundary.shell", Kind: plugin.StreamTerminal, RouteID: "boundary.shell"},
			{ID: "boundary.quota", Kind: plugin.StreamLogs, RouteID: "boundary.quota"},
			{ID: "boundary.crash", Kind: plugin.StreamLogs, RouteID: "boundary.crash"},
			{ID: "boundary.health", Kind: plugin.StreamMetrics, RouteID: "boundary.health"},
		},
	}
}

var purgeInput = &plugin.Schema{Groups: []plugin.Group{{Name: "Purge", Fields: []plugin.Field{
	{
		Key: "ids", Label: "Key IDs", Type: plugin.FieldText, Placeholder: "user:1, user:2",
		Help:        "Comma-separated keys to delete.",
		VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpNeq, Value: true}}},
	},
	{Key: "all", Label: "Purge every key", Type: plugin.FieldToggle},
}}}}

func (boundary) Routes() []plugin.Route {
	return []plugin.Route{
		{
			ID: "boundary.items", Method: plugin.MethodGet, Path: "/items", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.items",
			Handle: func(*plugin.RequestContext) (any, error) {
				return plugin.Page[map[string]any]{Items: []map[string]any{{"name": "a"}}}, nil
			},
		},
		{
			ID: "boundary.settings", Method: plugin.MethodGet, Path: "/settings", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.settings",
			Redact: []string{"config.*password*"},
			RedactWhen: []plugin.RedactWhen{{Path: "env", Field: "value", When: plugin.Condition{AnyOf: []plugin.Rule{
				{Field: "name", Op: plugin.OpContains, Value: "password"},
			}}}},
			Handle: func(*plugin.RequestContext) (any, error) {
				return map[string]any{
					"config": map[string]any{"app/db/password": "kv-secret", "host": "db.internal"},
					"env": []map[string]any{
						{"name": "DB_PASSWORD", "value": "env-secret"},
						{"name": "REGION", "value": "eu-west-1"},
					},
				}, nil
			},
		},
		{
			ID: "boundary.fail", Method: plugin.MethodGet, Path: "/fail", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.fail", Handle: fail,
		},
		{
			ID: "boundary.purge", Method: plugin.MethodPost, Path: "/purge", Permission: "boundary.write",
			Risk: plugin.RiskDestructive, AuditEvent: "boundary.purge", Input: purgeInput, ConfirmTarget: plugin.ConfirmConnection,
			CriticalWhen: &plugin.Condition{AnyOf: []plugin.Rule{
				{Field: "all", Op: plugin.OpEq, Value: true},
			}},
			Handle: func(*plugin.RequestContext) (any, error) { return map[string]any{"purged": true}, nil },
		},
		{
			ID: "boundary.logs", Method: plugin.MethodWS, Path: "/logs", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.logs", Stream: logs,
		},
		{
			ID: "boundary.quota", Method: plugin.MethodWS, Path: "/quota", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.quota",
			Stream: func(_ *plugin.RequestContext, client plugin.ClientStream) error {
				if _, err := io.WriteString(client, "reading\n"); err != nil {
					return err
				}
				return fmt.Errorf("%w: the log quota for this source is exhausted", plugin.ErrForbidden)
			},
		},
		{
			ID: "boundary.crash", Method: plugin.MethodWS, Path: "/crash", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.crash",
			Stream: func(_ *plugin.RequestContext, client plugin.ClientStream) error {
				if _, err := io.WriteString(client, "reading\n"); err != nil {
					return err
				}
				return errors.New(`dial tcp 10.0.4.7:5432: pq: password authentication failed for user "admin"`)
			},
		},
		{
			ID: "boundary.config.form", Method: plugin.MethodGet, Path: "/config/form", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.config.form",
			Handle: func(*plugin.RequestContext) (any, error) {
				return plugin.Schema{Groups: []plugin.Group{{Name: "Replication", Fields: []plugin.Field{
					{Key: "replicas", Label: "Replicas", Type: plugin.FieldNumber, Default: 3},
				}}}}, nil
			},
		},
		{
			ID: "boundary.config.apply", Method: plugin.MethodPatch, Path: "/config", Permission: "boundary.exec",
			Risk: plugin.RiskPrivileged, AuditEvent: "boundary.config.apply",
			Handle: func(*plugin.RequestContext) (any, error) { return map[string]any{"applied": true}, nil },
		},
		{
			ID: "boundary.health", Method: plugin.MethodWS, Path: "/health", Permission: "boundary.read",
			Risk: plugin.RiskSafe, AuditEvent: "boundary.health",
			Stream: func(rc *plugin.RequestContext, client plugin.ClientStream) error {
				return plugin.ServeMetrics(rc, client, time.Second, func(context.Context, time.Time) (map[string]any, error) {
					return map[string]any{"free": 12, "hits": 97, "load": 41}, nil
				})
			},
		},
		{
			ID: "boundary.shell", Method: plugin.MethodWS, Path: "/shell", Permission: "boundary.exec",
			Risk: plugin.RiskPrivileged, AuditEvent: "boundary.shell", Stream: shell,
		},
	}
}

var failures = map[string]error{
	"invalid_input":  plugin.ErrInvalidInput,
	"not_found":      plugin.ErrNotFound,
	"forbidden":      plugin.ErrForbidden,
	"already_exists": plugin.ErrAlreadyExists,
	"conflict":       plugin.ErrConflict,
	"unavailable":    plugin.ErrUnavailable,
	"not_supported":  plugin.ErrNotSupported,
	"too_large":      plugin.ErrTooLarge,
	"timeout":        context.DeadlineExceeded,
}

func fail(rc *plugin.RequestContext) (any, error) {
	kind := rc.Param("kind")
	switch kind {
	case "validation":
		return nil, &plugin.ValidationError{Fields: []plugin.FieldError{{Field: "name", Path: "name", Message: "name is taken"}}}
	case "fault":
		return nil, errors.New("driver panic at 0xdeadbeef")
	}
	if err, ok := failures[kind]; ok {
		return nil, fmt.Errorf("%w: the plugin refused %s", err, kind)
	}
	return nil, fmt.Errorf("%w: unknown kind %q", plugin.ErrInvalidInput, kind)
}

func logs(_ *plugin.RequestContext, client plugin.ClientStream) error {
	at := time.Date(2026, 12, 13, 7, 0, 0, 0, time.UTC)
	if _, err := io.WriteString(client, plugin.LogNoticeMark+"forged notice from the source\n"); err != nil {
		return err
	}
	if err := plugin.WriteLogLine(client, plugin.LogLine{Source: "app", At: at, Text: "line one\nline two"}); err != nil {
		return err
	}
	if err := plugin.WriteLogNotice(client, "No more lines"); err != nil {
		return err
	}
	<-client.Context().Done()
	return nil
}

func shell(_ *plugin.RequestContext, client plugin.ClientStream) error {
	upstream, echo := net.Pipe()
	go func() {
		_, _ = io.Copy(echo, echo)
		_ = echo.Close()
	}()
	defer func() { _ = upstream.Close() }()
	return plugin.ServeTerminal(client, &channel{Conn: upstream})
}

type channel struct{ net.Conn }

func (*channel) Kind() plugin.StreamKind { return plugin.StreamTerminal }

// Connect with hold set dials the host and keeps the conn past Close, as a
// careless plugin would, so the gateway's own cleanup can be tested.
func (boundary) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	s := &session{pin: cfg.String("pin")}
	if cfg.Bool("hold") && cfg.Net != nil {
		conn, err := cfg.Net.DialContext(ctx, "tcp", cfg.String("host"))
		if err != nil {
			return nil, err
		}
		s.held = conn
	}
	return s, nil
}

// CheckConfig refuses a host the schema cannot rule out.
func (boundary) CheckConfig(_ context.Context, config map[string]any) ([]plugin.FieldError, error) {
	if config["host"] == "forbidden.invalid" {
		return []plugin.FieldError{{Field: "host", Path: "host", Message: "this host is not allowed"}}, nil
	}
	return nil, nil
}

// ProbeConfig reads the fingerprint the target announces, through the
// gateway's transport.
func (boundary) ProbeConfig(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	host, _ := req.Config["host"].(string)
	if req.Net == nil {
		return plugin.ProbeResult{}, fmt.Errorf("%w: no transport", plugin.ErrUnavailable)
	}
	conn, err := req.Net.DialContext(ctx, "tcp", host)
	if err != nil {
		return plugin.ProbeResult{}, err
	}
	defer func() { _ = conn.Close() }()
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return plugin.ProbeResult{}, err
	}
	value := strings.TrimSpace(line)
	match := plugin.ProbeMatchNew
	if pin, _ := req.Config["pin"].(string); pin == value {
		match = plugin.ProbeMatchSame
	}
	return plugin.ProbeResult{Value: value, Summary: "Fingerprint " + value, Match: match}, nil
}

type session struct {
	pin  string
	held net.Conn
}

func (s *session) HealthCheck(context.Context) error {
	if s.pin == Fingerprint {
		return nil
	}
	return &plugin.UntrustedError{Challenge: plugin.TrustChallenge{
		Field: "pin", Value: Fingerprint, Kind: "fingerprint", Subject: "CN=boundary", Mismatch: s.pin != "",
	}}
}

func (*session) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}

func (*session) Close() error { return nil }

func main() {
	if v, err := strconv.Atoi(protocol); err == nil {
		handshake := grpcplugin.Handshake
		handshake.ProtocolVersion = uint(v)
		goplugin.Serve(&goplugin.ServeConfig{
			HandshakeConfig: handshake,
			Plugins:         grpcplugin.Plugins(boundary{}),
			GRPCServer:      goplugin.DefaultGRPCServer,
		})
		return
	}
	sdk.Serve(boundary{})
}
