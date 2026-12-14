package kubernetes

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/kube"
	"helm.sh/helm/v4/pkg/storage/driver"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	// helmRollbackTimeout bounds the rollback's hooks; resources are not waited
	// on, so a slow rollout never holds the request open.
	helmRollbackTimeout = 5 * time.Minute
	// helmMaxHistory matches the Helm CLI's default --history-max.
	helmMaxHistory = 10
)

// helmGetter hands the session's own clients to the Helm SDK, so it reaches the
// cluster over the same transport (direct or agent tunnel) and credentials.
type helmGetter struct {
	s  *Session
	ns string
}

func (g helmGetter) ToRESTConfig() (*rest.Config, error) { return rest.CopyConfig(g.s.rest), nil }

func (g helmGetter) ToDiscoveryClient() (discovery.CachedDiscoveryInterface, error) {
	return g.s.disco, nil
}

func (g helmGetter) ToRESTMapper() (meta.RESTMapper, error) { return g.s.mapper, nil }

func (g helmGetter) ToRawKubeConfigLoader() clientcmd.ClientConfig {
	return clientcmd.NewDefaultClientConfig(*clientcmdapi.NewConfig(), &clientcmd.ConfigOverrides{
		Context: clientcmdapi.Context{Namespace: g.ns},
	})
}

func (s *Session) helmConfig(ns string) (*action.Configuration, error) {
	cfg := action.NewConfiguration(action.ConfigurationSetLogger(slog.DiscardHandler))
	if err := cfg.Init(helmGetter{s: s, ns: ns}, ns, "secret"); err != nil {
		return nil, fmt.Errorf("%w: helm: %v", plugin.ErrUnavailable, err) //nolint:errorlint // classified as unavailable, never the cause's status
	}
	return cfg, nil
}

// HelmRollback rolls a release back to an earlier revision, recording a new
// revision as `helm rollback` does.
func HelmRollback(rc *plugin.RequestContext) (any, error) {
	s, ns, name, err := helmTarget(rc)
	if err != nil {
		return nil, err
	}
	revision, err := strconv.Atoi(strings.TrimSpace(rc.Param("revision")))
	if err != nil || revision <= 0 {
		return nil, fmt.Errorf("%w: revision must be a positive number", plugin.ErrInvalidInput)
	}
	// A rollback deletes the resources added since the target revision.
	if err := rc.Require(permDelete, plugin.RiskDestructive); err != nil {
		return nil, err
	}
	cfg, err := s.helmConfig(ns)
	if err != nil {
		return nil, err
	}
	rb := action.NewRollback(cfg)
	rb.Version = revision
	rb.Timeout = helmRollbackTimeout
	rb.WaitStrategy = kube.HookOnlyStrategy
	rb.MaxHistory = helmMaxHistory
	if err := rb.Run(name); err != nil {
		return nil, helmError(err)
	}
	return map[string]any{"release": name, "namespace": ns, "revision": revision}, nil
}

// helmError classifies the SDK's errors for the core's status mapping. The
// pending-operation error is unexported, so it is matched by its text.
func helmError(err error) error {
	switch {
	case errors.Is(err, driver.ErrReleaseNotFound):
		return fmt.Errorf("%w: %v", plugin.ErrNotFound, err) //nolint:errorlint // classified, never the cause's status
	case errors.Is(err, driver.ErrNoDeployedReleases), strings.Contains(err.Error(), "another operation"):
		return fmt.Errorf("%w: %v", plugin.ErrConflict, err) //nolint:errorlint // classified, never the cause's status
	}
	return err
}
