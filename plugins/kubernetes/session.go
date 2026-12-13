package kubernetes

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/discovery"
	memory "k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	kubeclient "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/remotecommand"
	metricsclient "k8s.io/metrics/pkg/client/clientset/versioned"

	"github.com/charlesng35/shellcn/plugins/shared/loopback"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Session is a live connection to one Kubernetes cluster. It holds every
// per-connection client; the plugin struct stays stateless. Heavy machinery
// (informers) is opened lazily and guarded by mu.
type Session struct {
	rest      *rest.Config
	clientset kubeclient.Interface
	dyn       dynamic.Interface
	disco     discovery.CachedDiscoveryInterface
	mapper    meta.RESTMapper
	metrics   metricsclient.Interface

	connID     string
	defaultNS  string
	metricsSrc string
	promURL    string

	transport plugin.Transport
	net       plugin.NetTransport

	// kubeconfig and contextName are the connection's (direct transport);
	// contexts lists the kubeconfig's other contexts only when switching is on.
	// A child session serves one switched-to context; parent is its root.
	kubeconfig  string
	contextName string
	contexts    []string
	parent      *Session

	// newExecutor overrides exec executor construction in tests; nil in production.
	newExecutor func(ns, pod string, opts *corev1.PodExecOptions, spdyOnly bool) (remotecommand.Executor, error)

	mu           sync.Mutex
	stopCh       chan struct{}
	stopped      bool
	bridge       *loopback.Bridge           // lazy, agent transport only
	pfTransports map[string]*http.Transport // lazy; pools port-forward tunnels per pod port
	hub          *watchHub                  // lazy; multiplexes resource watches
	usage        usageCache                 // short-lived metrics-server pod usage
	children     map[string]*Session        // lazy; one per switched-to context
}

// liveHub returns the per-session watch multiplexer, started on first use.
func (s *Session) liveHub() *watchHub {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub == nil && !s.stopped {
		s.hub = newWatchHub(s)
	}
	return s.hub
}

// Connect builds the REST config for the connection's transport and wires the
// typed, dynamic, discovery, RESTMapper, and metrics clients over it.
func Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	restCfg, err := buildRESTConfig(cfg)
	if err != nil {
		return nil, err
	}
	s := &Session{
		connID:     cfg.ConnectionID,
		defaultNS:  strings.TrimSpace(cfg.String("namespace")),
		metricsSrc: metricsSourceOrDefault(cfg.String("metrics_source")),
		promURL:    strings.TrimSpace(cfg.String("prometheus_url")),
		transport:  cfg.Transport,
		net:        cfg.Net,
	}
	if cfg.Transport != plugin.TransportAgent {
		s.kubeconfig = strings.TrimSpace(cfg.String("kubeconfig"))
		contexts, current, err := kubeconfigContexts(s.kubeconfig, strings.TrimSpace(cfg.String("context")))
		if err != nil {
			return nil, err
		}
		s.contextName = current
		if cfg.Bool("context_switching") {
			s.contexts = contexts
		}
	}
	if err := s.wireClients(restCfg); err != nil {
		return nil, err
	}
	if err := s.HealthCheck(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// wireClients builds the typed, dynamic, discovery, RESTMapper and metrics
// clients over restCfg; none of them contacts the cluster yet.
func (s *Session) wireClients(restCfg *rest.Config) error {
	restCfg.QPS = 50
	restCfg.Burst = 100
	restCfg.UserAgent = plugin.DefaultClientName

	clientset, err := kubeclient.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("%w: kubernetes client: %w", plugin.ErrUnavailable, err)
	}
	dyn, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("%w: dynamic client: %w", plugin.ErrUnavailable, err)
	}
	discoClient, err := discovery.NewDiscoveryClientForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("%w: discovery client: %w", plugin.ErrUnavailable, err)
	}
	cached := memory.NewMemCacheClient(discoClient)
	metricsClient, err := metricsclient.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("%w: metrics client: %w", plugin.ErrUnavailable, err)
	}
	s.rest = restCfg
	s.clientset = clientset
	s.dyn = dyn
	s.disco = cached
	s.mapper = restmapper.NewDeferredDiscoveryRESTMapper(cached)
	s.metrics = metricsClient
	s.stopCh = make(chan struct{})
	return nil
}

func metricsSourceOrDefault(v string) string {
	switch v {
	case metricsServer, metricsProm, metricsNone:
		return v
	default:
		return metricsServer
	}
}

// buildRESTConfig produces a rest.Config for the connection's transport. Agent
// transport requires the L7 (http_proxy) endpoint: the agent injects the
// target's credentials, so the gateway speaks plain HTTP over the tunnel. Direct
// transport builds the config from the user's kubeconfig.
func buildRESTConfig(cfg plugin.ConnectConfig) (*rest.Config, error) {
	if cfg.Transport == plugin.TransportAgent {
		baseURL, rt, ok := cfg.Net.HTTP()
		if !ok {
			return nil, fmt.Errorf("%w: agent transport must run in http_proxy (L7) mode", plugin.ErrUnavailable)
		}
		return &rest.Config{Host: baseURL, Transport: rt}, nil
	}

	raw := strings.TrimSpace(cfg.String("kubeconfig"))
	if raw == "" {
		return nil, fmt.Errorf("%w: kubeconfig is required for direct transport", plugin.ErrInvalidInput)
	}
	return kubeconfigRESTConfig(raw, strings.TrimSpace(cfg.String("context")))
}

// HealthCheck probes connectivity and auth with a context-bound /version call
// (allowed for every principal, so it never trips on a scoped credential).
func (s *Session) HealthCheck(ctx context.Context) error {
	if err := s.clientset.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Error(); err != nil {
		return fmt.Errorf("%w: kubernetes: %w", plugin.ErrUnavailable, err)
	}
	return nil
}

// OpenChannel is implemented in step 3 (pod logs/exec/port-forward); core
// resources stream via informer-backed watch routes, not channels.
func (s *Session) OpenChannel(_ context.Context, _ plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}

// Close stops lazily-started machinery (watches, the upgrade bridge) and the
// sessions of switched-to contexts.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, child := range s.children {
		_ = child.Close()
	}
	s.children = nil
	if !s.stopped {
		s.stopped = true
		close(s.stopCh)
	}
	if s.hub != nil {
		s.hub.Close()
		s.hub = nil
	}
	if s.bridge != nil {
		_ = s.bridge.Close()
		s.bridge = nil
	}
	for _, tr := range s.pfTransports {
		tr.CloseIdleConnections()
	}
	s.pfTransports = nil
	return nil
}

// upgradeConfig returns a rest.Config usable for SPDY/WebSocket upgrades
// (exec, attach, port-forward). For direct transport that is the kubeconfig
// config itself. For agent transport, client-go upgraders ignore a custom
// dialer, so we front the tunnel with a lazily-started loopback bridge and point
// the config at it.
func (s *Session) upgradeConfig() (*rest.Config, error) {
	if s.transport != plugin.TransportAgent {
		return rest.CopyConfig(s.rest), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, fmt.Errorf("%w: session closed", plugin.ErrUnavailable)
	}
	if s.bridge == nil {
		b, err := loopback.New(func(ctx context.Context) (net.Conn, error) {
			return s.net.DialContext(ctx, "tcp", agentUpgradeAddr)
		})
		if err != nil {
			return nil, fmt.Errorf("%w: upgrade bridge: %w", plugin.ErrUnavailable, err)
		}
		s.bridge = b
	}
	return &rest.Config{Host: s.bridge.Host()}, nil
}

// agentUpgradeAddr is a placeholder address the agent tunnel dialer ignores.
const agentUpgradeAddr = plugin.AgentInternalAddress

// Clientset exposes the typed client for built-in API groups.
func (s *Session) Clientset() kubeclient.Interface { return s.clientset }

// Dynamic exposes the unstructured client used for every kind, including CRDs.
func (s *Session) Dynamic() dynamic.Interface { return s.dyn }

// Mapper resolves a GroupVersionKind to its REST resource (and scope).
func (s *Session) Mapper() meta.RESTMapper { return s.mapper }

// Discovery exposes cached API discovery (kinds, CRDs, server version).
func (s *Session) Discovery() discovery.CachedDiscoveryInterface { return s.disco }

// Metrics exposes the metrics.k8s.io client (may be unavailable on a cluster
// without metrics-server; callers degrade gracefully).
func (s *Session) Metrics() metricsclient.Interface { return s.metrics }

// DefaultNamespace is the connection's configured default ("" = all namespaces).
func (s *Session) DefaultNamespace() string { return s.defaultNS }

// Unwrap recovers the concrete Session from a plugin.Session, looking through a
// wrapper (e.g. the recording layer) that exposes Session().
func Unwrap(sess plugin.Session) (*Session, error) {
	return plugin.SessionAs[*Session](sess, fmt.Errorf("%w: Kubernetes session unavailable", plugin.ErrUnavailable))
}
