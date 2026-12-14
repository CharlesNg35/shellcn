package kubernetes

import (
	"fmt"
	"slices"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// contextParam is the header scope param naming the kubeconfig context a
// request targets; blank is the connection's own context.
const contextParam = "context"

// contextScope offers the kubeconfig's other contexts in the header. It hides
// itself while there is nothing to switch to (switching off, one context, or
// agent transport).
func contextScope() plugin.ScopeFilter {
	return plugin.ScopeFilter{
		Param: contextParam, Label: "Context", Icon: plugin.Lucide("server-cog"), Control: plugin.ScopeSelect,
		OptionsSource:     &plugin.DataSource{RouteID: "kubernetes.contexts.list"},
		ValueField:        "name",
		LabelField:        "name",
		AllLabel:          "Connection's context",
		HideWithoutChoice: true,
	}
}

// forContext returns the session serving the named context: this one for a
// blank name or its own context, else a lazily built child session over the
// same kubeconfig. Only a context the connection allows switching to is
// served; nothing falls back to another cluster.
func (s *Session) forContext(name string) (*Session, error) {
	if name == "" || name == s.contextName {
		return s, nil
	}
	if !slices.Contains(s.contexts, name) {
		if len(s.contexts) == 0 {
			return nil, fmt.Errorf("%w: this connection does not allow switching contexts", plugin.ErrForbidden)
		}
		return nil, fmt.Errorf("%w: the kubeconfig has no context named %q", plugin.ErrInvalidInput, name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, fmt.Errorf("%w: session closed", plugin.ErrUnavailable)
	}
	if child, ok := s.children[name]; ok {
		return child, nil
	}
	restCfg, err := kubeconfigRESTConfig(s.kubeconfig, name)
	if err != nil {
		return nil, err
	}
	child := &Session{
		connID: s.connID, defaultNS: s.defaultNS, metricsSrc: s.metricsSrc, promURL: s.promURL,
		transport: s.transport, net: s.net, kubeconfig: s.kubeconfig, contextName: name, parent: s,
	}
	if err := child.wireClients(restCfg); err != nil {
		return nil, err
	}
	if s.children == nil {
		s.children = map[string]*Session{}
	}
	s.children[name] = child
	return child, nil
}

// ListContexts lists the contexts a user may switch to, other than the
// connection's own (the scope's "Connection's context" entry).
func ListContexts(rc *plugin.RequestContext) (any, error) {
	s, err := Unwrap(rc.Session)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, name := range s.contexts {
		if name != s.contextName {
			rows = append(rows, map[string]any{"name": name})
		}
	}
	return plugin.PageRows(rc, rows)
}
