package kubernetes

import (
	"context"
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

const tokenMarker = "tok-MARKER-9f3a"

// client-go prints whole entries in some errors; none of that may reach the
// message, which the client, the log and the audit trail all see.
func TestKubeconfigErrorsNeverCarryEntryContent(t *testing.T) {
	duplicate := kubeconfigWith("", "    token: "+tokenMarker+"\n    client-key-data: a2V5LU1BUktFUg==\n") + `- name: admin
  user:
    token: ` + tokenMarker + `
`
	badYAML := kubeconfigWith("", "    token: "+tokenMarker+"\n") + "  bad: [unclosed " + tokenMarker + "\n"
	noCluster := strings.Replace(kubeconfigWith("", "    token: "+tokenMarker+"\n"), "cluster: prod, user", "cluster: missing, user", 1)
	cases := []struct{ name, kubeconfig, want string }{
		{"duplicate user", duplicate, `name "admin" more than once`},
		{"bad yaml", badYAML, "not valid YAML"},
		{"context names a missing cluster", noCluster, "incomplete"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildRESTConfig(plugin.ConnectConfig{Transport: plugin.TransportDirect, Config: map[string]any{"kubeconfig": tc.kubeconfig}})
			if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want an invalid-input error saying %q", err, tc.want)
			}
			for _, secret := range []string{tokenMarker, "a2V5LU1BUktFUg"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaks entry content %q: %v", secret, err)
				}
			}
		})
	}
}

func TestCheckConfigRefusesABadKubeconfigOnSave(t *testing.T) {
	p := New()
	fields, err := p.CheckConfig(context.Background(), map[string]any{
		"kubeconfig": kubeconfigWith("", "    tokenFile: /var/run/secrets/kubernetes.io/serviceaccount/token\n"),
	})
	if err != nil || len(fields) != 1 || fields[0].Field != "kubeconfig" || !strings.Contains(fields[0].Message, "tokenFile") {
		t.Fatalf("fields = %+v, err = %v; want one kubeconfig field error naming tokenFile", fields, err)
	}

	fields, _ = p.CheckConfig(context.Background(), map[string]any{
		"kubeconfig": kubeconfigWith("", "    token: "+tokenMarker+"\n"), "context": "staging",
	})
	if len(fields) != 1 || fields[0].Field != "context" || strings.Contains(fields[0].Message, tokenMarker) {
		t.Fatalf("fields = %+v; want the context field flagged", fields)
	}

	for _, ok := range []map[string]any{
		{"kubeconfig": kubeconfigWith("", "    token: inline\n")},
		{"kubeconfig": ""},
		{},
	} {
		if fields, err := p.CheckConfig(context.Background(), ok); err != nil || len(fields) != 0 {
			t.Fatalf("CheckConfig(%v) = %+v, %v; want accepted", ok, fields, err)
		}
	}
}
