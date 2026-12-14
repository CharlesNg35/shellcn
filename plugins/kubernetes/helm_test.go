package kubernetes

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func helmSecretPayload(t *testing.T, relJSON string) []byte {
	t.Helper()
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	if _, err := w.Write([]byte(relJSON)); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	// Secret.Data["release"] holds base64(gzip(json)); the typed client has
	// already base64-decoded the Secret's outer layer.
	return []byte(base64.StdEncoding.EncodeToString(gz.Bytes()))
}

func TestDecodeHelmRelease(t *testing.T) {
	payload := helmSecretPayload(t, `{"name":"foo","namespace":"bar","version":3,"info":{"status":"deployed"},"chart":{"metadata":{"name":"foo","version":"1.2.3","appVersion":"4.5"}}}`)
	rel, err := decodeHelmRelease(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rel.Name != "foo" || rel.Version != 3 || rel.Info.Status != "deployed" || rel.Chart.Metadata.Version != "1.2.3" {
		t.Fatalf("release = %+v", rel)
	}
}

func TestHelmReleasesKeepsLatestRevision(t *testing.T) {
	secretName := func(rev int) string { return fmt.Sprintf("sh.helm.release.v1.web.v%d", rev) }
	secret := func(rev int) obj {
		rel := fmt.Sprintf(`{"name":"web","namespace":"prod","version":%d,"info":{"status":"deployed"},"chart":{"metadata":{"name":"web","version":"1.%d.0","appVersion":"4.5"}}}`, rev, rev)
		return obj{
			"metadata": obj{"name": secretName(rev), "namespace": "prod", "labels": obj{
				"owner": "helm", "name": "web", "version": strconv.Itoa(rev), "status": "deployed",
			}},
			"data": obj{"release": base64.StdEncoding.EncodeToString(helmSecretPayload(t, rel))},
		}
	}

	var fetched []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/prod/secrets", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("labelSelector"); !strings.Contains(got, "owner=helm") {
			t.Errorf("labelSelector = %q, want the helm owner selector", got)
		}
		if got := r.URL.Query().Get("limit"); got == "" {
			t.Error("release Secrets must be listed with a limit")
		}
		// Only ObjectMeta is asked for, so the gzipped payloads stay on the server.
		if got := r.Header.Get("Accept"); !strings.Contains(got, "PartialObjectMetadataList") {
			t.Errorf("Accept = %q, want PartialObjectMetadataList", got)
		}
		writeJSON(w, obj{"apiVersion": "v1", "kind": "SecretList", "items": []any{secret(1), secret(2)}})
	})
	for _, rev := range []int{1, 2} {
		mux.HandleFunc("/api/v1/namespaces/prod/secrets/"+secretName(rev), func(w http.ResponseWriter, r *http.Request) {
			fetched = append(fetched, r.URL.Path)
			writeJSON(w, secret(rev))
		})
	}
	sess := connectTo(t, mux)

	out, err := HelmReleases(rc(sess, map[string]string{"namespace": "prod"}))
	if err != nil {
		t.Fatalf("releases: %v", err)
	}
	items := out.(plugin.Page[Row]).Items
	if len(items) != 1 || items[0]["revision"] != int64(2) {
		t.Fatalf("expected one release at latest revision 2: %+v", items)
	}
	if items[0]["chart"] != "web-1.2.0" || items[0]["status"] != "deployed" || items[0]["appVersion"] != "4.5" {
		t.Fatalf("row should carry the decoded release detail: %+v", items[0])
	}
	// Superseded revisions are identified from labels and never inflated.
	if len(fetched) != 1 || !strings.HasSuffix(fetched[0], secretName(2)) {
		t.Fatalf("only the winning revision should be fetched, got %v", fetched)
	}
}

func TestHelmReleaseDetail(t *testing.T) {
	rel := `{"name":"web","namespace":"prod","version":3,"info":{"status":"deployed","notes":"hello"},"chart":{"metadata":{"name":"web","version":"1.0.0"}}}`
	body := obj{
		"metadata": obj{"name": "sh.helm.release.v1.web.v3", "namespace": "prod", "labels": obj{
			"owner": "helm", "name": "web", "version": "3", "status": "deployed",
		}},
		"data": obj{"release": base64.StdEncoding.EncodeToString(helmSecretPayload(t, rel))},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/prod/secrets", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("labelSelector"); !strings.Contains(got, "name=web") {
			t.Errorf("detail should narrow to one release, labelSelector = %q", got)
		}
		writeJSON(w, obj{"apiVersion": "v1", "kind": "SecretList", "items": []any{body}})
	})
	mux.HandleFunc("/api/v1/namespaces/prod/secrets/sh.helm.release.v1.web.v3", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, body)
	})
	sess := connectTo(t, mux)

	out, err := HelmRelease(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	got := out.(map[string]any)
	if got["revision"] != 3 || got["notes"] != "hello" {
		t.Fatalf("release detail = %+v", got)
	}
}

// helmRevisionServer serves a release's revision Secrets, newest last.
func helmRevisionServer(t *testing.T, statuses []string, config string) *http.ServeMux {
	t.Helper()
	secretName := func(rev int) string { return fmt.Sprintf("sh.helm.release.v1.web.v%d", rev) }
	secret := func(rev int) obj {
		rel := fmt.Sprintf(`{"name":"web","namespace":"prod","version":%d,"config":%s,"info":{"status":%q,"last_deployed":"2026-12-0%dT10:00:00Z","description":"Upgrade %d"},"chart":{"metadata":{"name":"web","version":"1.%d.0","appVersion":"4.5"}}}`,
			rev, config, statuses[rev-1], rev, rev, rev)
		return obj{
			"metadata": obj{"name": secretName(rev), "namespace": "prod", "labels": obj{
				"owner": "helm", "name": "web", "version": strconv.Itoa(rev), "status": statuses[rev-1],
			}},
			"data": obj{"release": base64.StdEncoding.EncodeToString(helmSecretPayload(t, rel))},
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/prod/secrets", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("labelSelector"); !strings.Contains(got, "name=web") {
			t.Errorf("labelSelector = %q, want one release", got)
		}
		items := []any{}
		for rev := range statuses {
			items = append(items, secret(rev+1))
		}
		writeJSON(w, obj{"apiVersion": "v1", "kind": "SecretList", "items": items})
	})
	for rev := 1; rev <= len(statuses); rev++ {
		mux.HandleFunc("/api/v1/namespaces/prod/secrets/"+secretName(rev), func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, secret(rev))
		})
	}
	return mux
}

func TestHelmHistoryListsRevisionsNewestFirst(t *testing.T) {
	sess := connectTo(t, helmRevisionServer(t, []string{"superseded", "superseded", "deployed"}, `{}`))
	out, err := HelmHistory(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	items := out.(plugin.Page[Row]).Items
	if len(items) != 3 {
		t.Fatalf("want 3 revisions, got %d", len(items))
	}
	if items[0]["revision"] != int64(3) || items[0]["current"] != true || items[0]["status"] != "deployed" {
		t.Fatalf("newest revision first and current: %+v", items[0])
	}
	if items[2]["revision"] != int64(1) || items[2]["current"] != false || items[2]["chart"] != "web-1.1.0" || items[2]["description"] != "Upgrade 1" {
		t.Fatalf("oldest revision last, decoded: %+v", items[2])
	}
	// The rollback action addresses a row by these fields.
	if items[1]["release"] != "web" || items[1]["namespace"] != "prod" {
		t.Fatalf("row must carry its release and namespace: %+v", items[1])
	}
}

func TestHelmValuesShowsUserSuppliedValues(t *testing.T) {
	sess := connectTo(t, helmRevisionServer(t, []string{"deployed"}, `{"replicaCount":3,"image":{"tag":"1.2"}}`))
	out, err := HelmValues(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("values: %v", err)
	}
	content := out.(string)
	if !strings.Contains(content, "replicaCount: 3") || !strings.Contains(content, "tag: \"1.2\"") {
		t.Fatalf("values YAML = %q", content)
	}

	sess = connectTo(t, helmRevisionServer(t, []string{"deployed"}, `{}`))
	out, err = HelmValues(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("values: %v", err)
	}
	if content := out.(string); !strings.Contains(content, "No user-supplied values") {
		t.Fatalf("a release without overrides should say so: %q", content)
	}
}

func TestHelmRollbackValidatesItsTarget(t *testing.T) {
	sess := connectTo(t, http.NewServeMux())
	for _, params := range []map[string]string{
		{"name": "web", "revision": "1"},
		{"namespace": "prod", "revision": "1"},
		{"namespace": "prod", "name": "web"},
		{"namespace": "prod", "name": "web", "revision": "0"},
		{"namespace": "prod", "name": "web", "revision": "two"},
	} {
		if _, err := HelmRollback(rc(sess, params)); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("params %v: err = %v, want invalid input", params, err)
		}
	}
}

func TestHelmRollbackNeedsDeletePermission(t *testing.T) {
	sess := connectTo(t, http.NewServeMux())
	params := map[string]string{"namespace": "prod", "name": "web", "revision": "1"}

	if _, err := HelmRollback(rc(sess, params)); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("without the core's check: err = %v, want forbidden", err)
	}

	var asked []string
	deny := func(_ context.Context, perm string, risk plugin.RiskLevel) error {
		asked = append(asked, perm)
		if perm == permDelete && risk == plugin.RiskDestructive {
			return plugin.ErrForbidden
		}
		return nil
	}
	if _, err := HelmRollback(rc(sess, params).WithPermissionCheck(deny)); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("write without delete: err = %v, want forbidden", err)
	}
	if len(asked) != 1 || asked[0] != permDelete {
		t.Fatalf("asked %v, want only %s", asked, permDelete)
	}

	allow := func(context.Context, string, plugin.RiskLevel) error { return nil }
	if _, err := HelmRollback(rc(sess, params).WithPermissionCheck(allow)); errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("with delete the rollback must reach the cluster, got %v", err)
	}
}

func TestHelmRollbackIsCritical(t *testing.T) {
	for _, r := range New().Routes() {
		if r.ID == "kubernetes.helm.rollback" {
			if !r.Critical || r.Permission != permWrite {
				t.Fatalf("helm rollback route = %+v, want critical write", r)
			}
			return
		}
	}
	t.Fatal("no kubernetes.helm.rollback route")
}

const helmSecretValues = `{
	"replicaCount": 2,
	"postgresql": {"auth": {"username": "app", "password": "S3cretPG!", "postgresPassword": "rootpw"}},
	"apiToken": "tok-abc",
	"secrets": {"stripe": "sk_live_1", "list": ["a1", "b2"]},
	"env": [{"name": "DB_PASSWORD", "value": "envpw"}, {"name": "LOG_LEVEL", "value": "debug"}],
	"tls": {"privateKey": "-----BEGIN KEY-----"}
}`

func TestHelmValuesMaskSecretsByKeyName(t *testing.T) {
	sess := connectTo(t, helmRevisionServer(t, []string{"deployed"}, helmSecretValues))
	out, err := HelmValues(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("values: %v", err)
	}
	content := out.(string)
	for _, secret := range []string{"S3cretPG!", "rootpw", "tok-abc", "sk_live_1", "a1", "b2", "envpw", "BEGIN KEY"} {
		if strings.Contains(content, secret) {
			t.Errorf("masked values leak %q:\n%s", secret, content)
		}
	}
	for _, kept := range []string{"replicaCount: 2", "name: DB_PASSWORD", "value: debug", helmMaskedNote} {
		if !strings.Contains(content, kept) {
			t.Errorf("masked values lost %q:\n%s", kept, content)
		}
	}
}

// The leaks the r2 review found: names the SQL column patterns missed and
// secrets carried inside a value.
func TestHelmValuesMaskTheReviewedLeaks(t *testing.T) {
	values := `{
		"env": [{"name": "DB_PASS", "value": "leak-env"}],
		"data": {"pass": "bGVhay1kYXRh"},
		"redis": {"auth": {"pass": "leak-redis"}},
		"smtp": {"pwd": "leak-smtp"},
		"tls": {"crt": "public-cert", "key": "-----BEGIN RSA PRIVATE KEY-----\nleak-pem\n-----END RSA PRIVATE KEY-----"},
		"s3": {"accessKey": "leak-access", "bucket": "assets"},
		"jwt": {"signingKey": "leak-signing"},
		"encryptionKey": "leak-encryption",
		"externalDatabase": {"url": "postgres://app:leak-url@db:5432/prod"},
		"dsn": "host=db user=app password=leak-dsn dbname=prod"
	}`
	sess := connectTo(t, helmRevisionServer(t, []string{"deployed"}, values))
	out, err := HelmValues(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("values: %v", err)
	}
	content := out.(string)
	for _, secret := range []string{"leak-env", "bGVhay1kYXRh", "leak-redis", "leak-smtp", "leak-pem", "leak-access", "leak-signing", "leak-encryption", "leak-url", "leak-dsn"} {
		if strings.Contains(content, secret) {
			t.Errorf("masked values leak %q:\n%s", secret, content)
		}
	}
	for _, kept := range []string{"name: DB_PASS", "bucket: assets", "postgres://app:", "@db:5432/prod", "user=app", "dbname=prod"} {
		if !strings.Contains(content, kept) {
			t.Errorf("masking lost %q:\n%s", kept, content)
		}
	}
}

func TestHelmValuesRevealShowsEverything(t *testing.T) {
	sess := connectTo(t, helmRevisionServer(t, []string{"deployed"}, helmSecretValues))
	out, err := HelmValuesReveal(rc(sess, map[string]string{"namespace": "prod", "name": "web"}))
	if err != nil {
		t.Fatalf("reveal: %v", err)
	}
	content := out.(string)
	if !strings.Contains(content, "password: S3cretPG!") || !strings.Contains(content, "value: envpw") || strings.Contains(content, plugin.RedactedValue) {
		t.Fatalf("revealed values = %s", content)
	}
}

func TestHelmValuesRoutesGuardTheReveal(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range New().Routes() {
		routes[r.ID] = r
	}
	if r := routes["kubernetes.helm.values"]; r.Permission != permRead || r.RevealsSecret {
		t.Fatalf("masked values route = %+v", r)
	}
	r, ok := routes["kubernetes.helm.values.reveal"]
	if !ok || r.Permission != permRevealSecrets || r.Risk != plugin.RiskPrivileged || !r.RevealsSecret || r.AuditEvent == "" {
		t.Fatalf("reveal route = %+v, want the Secret reveal's grant, privileged, audited", r)
	}
	for _, a := range New().Manifest().Actions {
		if a.ID == "kubernetes.helm.values.reveal" {
			if !a.Confirm || a.RouteID != r.ID {
				t.Fatalf("reveal action = %+v, want a confirm on the reveal route", a)
			}
			return
		}
	}
	t.Fatal("no reveal values action")
}
