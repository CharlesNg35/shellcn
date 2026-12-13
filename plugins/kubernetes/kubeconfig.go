package kubernetes

import (
	"fmt"
	"maps"
	"slices"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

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
