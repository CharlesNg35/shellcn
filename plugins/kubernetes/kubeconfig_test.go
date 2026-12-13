package kubernetes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func kubeconfigWith(cluster, user string) string {
	return `apiVersion: v1
kind: Config
clusters:
- name: prod
  cluster:
    server: https://attacker.example:6443
` + cluster + `contexts:
- name: prod
  context: {cluster: prod, user: admin}
current-context: prod
users:
- name: admin
  user:
` + user
}

func TestBuildRESTConfigRejectsGatewayFilesProgramsAndProxies(t *testing.T) {
	const inlineUser = "    token: inline-token\n"
	cases := []struct {
		name, cluster, user, want string
	}{
		{"tokenFile", "", "    tokenFile: /var/run/secrets/kubernetes.io/serviceaccount/token\n", "tokenFile"},
		{"client-certificate", "", "    client-certificate: /etc/shellcn/tls.crt\n    client-key-data: a2V5\n", "client-certificate-data"},
		{"client-key", "", "    client-certificate-data: Y2VydA==\n    client-key: /etc/shellcn/tls.key\n", "client-key-data"},
		{"certificate-authority", "    certificate-authority: /etc/ssl/private/ca.pem\n", inlineUser, "certificate-authority-data"},
		{"proxy-url", "    proxy-url: http://169.254.169.254\n", inlineUser, "proxy-url"},
		{"exec", "", "    exec:\n      apiVersion: client.authentication.k8s.io/v1\n      command: /bin/sh\n", "exec credential plugin"},
		{"auth-provider", "", "    auth-provider:\n      name: oidc\n      config: {client-id: x}\n", "auth-provider"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildRESTConfig(plugin.ConnectConfig{
				Transport: plugin.TransportDirect,
				Config:    map[string]any{"kubeconfig": kubeconfigWith(tc.cluster, tc.user)},
			})
			if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want an invalid-input error naming %q", err, tc.want)
			}
			if strings.Contains(tc.want, "-data") || tc.want == "tokenFile" {
				if !strings.Contains(err.Error(), "--flatten") {
					t.Fatalf("err = %v, want the kubectl --flatten tip", err)
				}
			}
		})
	}
}

// A file field on an entry the current context doesn't use is rejected too:
// the context is a separate setting and may point at it later.
func TestBuildRESTConfigRejectsFileFieldsOnUnusedEntries(t *testing.T) {
	kubeconfig := kubeconfigWith("", "    token: inline-token\n") + `- name: other
  user:
    tokenFile: /etc/passwd
`
	_, err := buildRESTConfig(plugin.ConnectConfig{Transport: plugin.TransportDirect, Config: map[string]any{"kubeconfig": kubeconfig}})
	if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), `user "other"`) {
		t.Fatalf("err = %v, want the unused user's tokenFile rejected", err)
	}
}

// The gateway never reads the file a tokenFile names, so its content can't be
// sent anywhere.
func TestBuildRESTConfigNeverReadsTheTokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("gateway-sa-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := buildRESTConfig(plugin.ConnectConfig{
		Transport: plugin.TransportDirect,
		Config:    map[string]any{"kubeconfig": kubeconfigWith("", "    tokenFile: "+path+"\n")},
	})
	if err == nil || cfg != nil {
		t.Fatalf("cfg = %+v, err = %v; want no config built", cfg, err)
	}
	if strings.Contains(err.Error(), "gateway-sa-token") {
		t.Fatal("the error leaks the file's content")
	}
}

func TestBuildRESTConfigAcceptsAnInlineKubeconfig(t *testing.T) {
	cluster := "    certificate-authority-data: Y2E=\n    tls-server-name: kube.internal\n"
	user := "    client-certificate-data: Y2VydA==\n    client-key-data: a2V5\n    token: inline-token\n"
	cfg, err := buildRESTConfig(plugin.ConnectConfig{
		Transport: plugin.TransportDirect,
		Config:    map[string]any{"kubeconfig": kubeconfigWith(cluster, user)},
	})
	if err != nil {
		t.Fatalf("inline kubeconfig rejected: %v", err)
	}
	if cfg.Host != "https://attacker.example:6443" || cfg.BearerToken != "inline-token" ||
		string(cfg.CAData) != "ca" || string(cfg.CertData) != "cert" || string(cfg.KeyData) != "key" {
		t.Fatalf("rest config = %+v", cfg)
	}
}
