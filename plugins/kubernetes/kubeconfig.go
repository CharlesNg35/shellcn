package kubernetes

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// kubeconfigRESTConfig parses a pasted kubeconfig, refuses what checkKubeconfig
// refuses, and builds the client config for the named (or current) context.
func kubeconfigRESTConfig(raw, contextName string) (*rest.Config, error) {
	apiCfg, err := clientcmd.Load([]byte(raw))
	if err != nil {
		return nil, kubeconfigParseError(err)
	}
	if err := checkKubeconfig(apiCfg); err != nil {
		return nil, err
	}
	if _, ok := apiCfg.Contexts[contextName]; contextName != "" && !ok {
		return nil, fmt.Errorf("%w: kubeconfig has no context named %q", plugin.ErrInvalidInput, contextName)
	}
	overrides := &clientcmd.ConfigOverrides{CurrentContext: contextName}
	restCfg, err := clientcmd.NewDefaultClientConfig(*apiCfg, overrides).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("%w: kubeconfig is incomplete: its current-context (or the context named here) must name a cluster with a server and an existing user", plugin.ErrInvalidInput)
	}
	// Belt and braces over checkKubeconfig: nothing the gateway would read or
	// run may survive into the client config.
	if restCfg.ExecProvider != nil || restCfg.AuthProvider != nil || restCfg.BearerTokenFile != "" ||
		restCfg.CertFile != "" || restCfg.KeyFile != "" || restCfg.CAFile != "" || restCfg.Proxy != nil {
		return nil, fmt.Errorf("%w: kubeconfig refers to gateway files, programs or proxies; paste a self-contained kubeconfig with inline *-data fields", plugin.ErrInvalidInput)
	}
	return restCfg, nil
}

// kubeconfigContexts lists a kubeconfig's context names, sorted, and the one
// contextName (or, blank, its current-context) resolves to.
func kubeconfigContexts(raw, contextName string) ([]string, string, error) {
	apiCfg, err := clientcmd.Load([]byte(raw))
	if err != nil {
		return nil, "", kubeconfigParseError(err)
	}
	if err := checkKubeconfig(apiCfg); err != nil {
		return nil, "", err
	}
	if contextName == "" {
		contextName = apiCfg.CurrentContext
	}
	return slices.Sorted(maps.Keys(apiCfg.Contexts)), contextName, nil
}

var (
	kubeconfigDuplicate = regexp.MustCompile(`duplicate name "([^"]{0,128})"`)
	kubeconfigYAMLLine  = regexp.MustCompile(`line (\d+)`)
)

// kubeconfigParseError never passes client-go's text through, nor does the
// build step above: some of its errors print whole entries, inline tokens and
// keys included, and the message reaches the client, the log and the audit
// trail.
func kubeconfigParseError(err error) error {
	msg := err.Error()
	if m := kubeconfigDuplicate.FindStringSubmatch(msg); m != nil {
		return fmt.Errorf("%w: kubeconfig lists the name %q more than once in one of its lists", plugin.ErrInvalidInput, m[1])
	}
	if strings.Contains(msg, "yaml") {
		if m := kubeconfigYAMLLine.FindStringSubmatch(msg); m != nil {
			return fmt.Errorf("%w: kubeconfig is not valid YAML (line %s)", plugin.ErrInvalidInput, m[1])
		}
	}
	return fmt.Errorf("%w: kubeconfig could not be read; paste a kubeconfig with clusters, users and contexts", plugin.ErrInvalidInput)
}

// CheckConfig refuses an unusable kubeconfig when the connection is saved,
// with the same rules and messages as connecting. A retained kubeconfig (left
// blank on edit) and agent transport (no kubeconfig) are skipped.
func (p *Plugin) CheckConfig(_ context.Context, config map[string]any) ([]plugin.FieldError, error) {
	raw, _ := config["kubeconfig"].(string)
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	contextName, _ := config["context"].(string)
	contextName = strings.TrimSpace(contextName)
	if _, err := kubeconfigRESTConfig(strings.TrimSpace(raw), contextName); err != nil {
		field := "kubeconfig"
		if contextName != "" && strings.Contains(err.Error(), "no context named") {
			field = "context"
		}
		msg := strings.TrimPrefix(err.Error(), plugin.ErrInvalidInput.Error()+": ")
		return []plugin.FieldError{{Field: field, Path: field, Message: strings.ToUpper(msg[:1]) + msg[1:] + "."}}, nil
	}
	return nil, nil
}

// checkKubeconfig rejects every kubeconfig field that makes the gateway read a
// local file, run a program or route through another host. client-go would
// read a tokenFile or client-key path on the gateway and send its content to
// the kubeconfig's server, so a pasted kubeconfig could exfiltrate any gateway
// file, including the gateway's own service account token. Every entry is
// checked, not just the current context's, since the context is a separate
// setting that can change later.
func checkKubeconfig(cfg *clientcmdapi.Config) error {
	for _, name := range slices.Sorted(maps.Keys(cfg.Clusters)) {
		c := cfg.Clusters[name]
		if c == nil {
			continue
		}
		if c.CertificateAuthority != "" {
			return fileFieldError("cluster", name, "certificate-authority", "certificate-authority-data")
		}
		if c.ProxyURL != "" {
			return fmt.Errorf("%w: kubeconfig cluster %q sets proxy-url, which is not allowed; the gateway connects to the server directly", plugin.ErrInvalidInput, name)
		}
		if c.LocationOfOrigin != "" {
			return originError("cluster", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.AuthInfos)) {
		u := cfg.AuthInfos[name]
		if u == nil {
			continue
		}
		switch {
		case u.TokenFile != "":
			return fmt.Errorf("%w: kubeconfig user %q sets tokenFile, which reads a file on the gateway; paste the token itself in token"+flattenTip, plugin.ErrInvalidInput, name)
		case u.ClientCertificate != "":
			return fileFieldError("user", name, "client-certificate", "client-certificate-data")
		case u.ClientKey != "":
			return fileFieldError("user", name, "client-key", "client-key-data")
		case u.Exec != nil:
			return fmt.Errorf("%w: kubeconfig user %q uses an exec credential plugin, which is not allowed; use a token or an inline client certificate", plugin.ErrInvalidInput, name)
		case u.AuthProvider != nil:
			return fmt.Errorf("%w: kubeconfig user %q uses the %q auth-provider, which is not allowed; use a token or an inline client certificate", plugin.ErrInvalidInput, name, u.AuthProvider.Name)
		case u.LocationOfOrigin != "":
			return originError("user", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Contexts)) {
		if c := cfg.Contexts[name]; c != nil && c.LocationOfOrigin != "" {
			return originError("context", name)
		}
	}
	return nil
}

// flattenTip is how a user turns file references into the inline form.
const flattenTip = " (kubectl config view --raw --flatten --minify prints one)"

func fileFieldError(entry, name, field, inline string) error {
	return fmt.Errorf("%w: kubeconfig %s %q sets %s, a file path on the gateway; paste the content inline as %s instead"+flattenTip, plugin.ErrInvalidInput, entry, name, field, inline)
}

func originError(entry, name string) error {
	return fmt.Errorf("%w: kubeconfig %s %q refers to a file on the gateway; paste a self-contained kubeconfig with inline *-data fields"+flattenTip, plugin.ErrInvalidInput, entry, name)
}
