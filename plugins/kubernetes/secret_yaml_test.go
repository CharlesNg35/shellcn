package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// fakeSecretServer is an apiserver holding one Secret that enforces
// resourceVersion preconditions on update, like the real apiserver.
type fakeSecretServer struct {
	mu     sync.Mutex
	rv     int
	data   map[string]any
	labels map[string]any
	puts   []map[string]any
}

func (f *fakeSecretServer) object() obj {
	return obj{
		"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
		"metadata": obj{"name": "db", "namespace": "default", "resourceVersion": strconv.Itoa(f.rv), "labels": f.labels},
		"data":     f.data,
	}
}

func (f *fakeSecretServer) mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"kind": "APIVersions", "versions": []any{"v1"}})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"kind": "APIGroupList", "groups": []any{}})
	})
	mux.HandleFunc("/api/v1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"kind": "APIResourceList", "groupVersion": "v1", "resources": []any{obj{"name": "secrets", "namespaced": true, "kind": "Secret"}}})
	})
	mux.HandleFunc("/api/v1/namespaces/default/secrets/db", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == http.MethodPut {
			raw, _ := io.ReadAll(r.Body)
			var doc map[string]any
			_ = json.Unmarshal(raw, &doc)
			f.puts = append(f.puts, doc)
			meta, _ := doc["metadata"].(map[string]any)
			if meta["resourceVersion"] != strconv.Itoa(f.rv) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(obj{"kind": "Status", "apiVersion": "v1", "status": "Failure", "reason": "Conflict", "code": 409, "message": "the object has been modified"})
				return
			}
			if !strings.Contains(r.URL.RawQuery, "dryRun") {
				f.rv++
				f.data, _ = doc["data"].(map[string]any)
				f.labels, _ = meta["labels"].(map[string]any)
			}
		}
		writeJSON(w, f.object())
	})
	return mux
}

func newFakeSecret(t *testing.T) (*fakeSecretServer, plugin.Session) {
	t.Helper()
	f := &fakeSecretServer{rv: 10, data: map[string]any{"password": "c2VjcmV0", "user": "YWRtaW4="}, labels: map[string]any{"app": "db"}}
	return f, connectTo(t, f.mux())
}

func loadSecretYAML(t *testing.T, sess plugin.Session) string {
	t.Helper()
	out, err := GetYAML(rc(sess, map[string]string{"kind": "secret", "namespace": "default", "name": "db"}))
	if err != nil {
		t.Fatalf("get yaml: %v", err)
	}
	return out.(string)
}

func applyYAML(sess plugin.Session, content, original string, force bool) (map[string]any, error) {
	body, _ := json.Marshal(map[string]any{"content": content, "original": original, "force": force})
	res, err := ApplyYAML(plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, sess, nil, nil, body))
	if err != nil {
		return nil, err
	}
	return res.(map[string]any), nil
}

var maskedLine = regexp.MustCompile(`(?m)^  password: <redacted:[0-9a-f]{12}>\n?`)

func TestSecretYAMLMasksValuesButKeepsKeys(t *testing.T) {
	_, sess := newFakeSecret(t)
	content := loadSecretYAML(t, sess)
	if strings.Contains(content, "c2VjcmV0") || strings.Contains(content, "YWRtaW4=") {
		t.Fatalf("secret values leaked into the editor: %q", content)
	}
	if !maskedLine.MatchString(content) || !regexp.MustCompile(`(?m)^  user: <redacted:[0-9a-f]{12}>$`).MatchString(content) {
		t.Fatalf("secret keys should be listed with masked values: %q", content)
	}
}

func TestSecretYAMLSaveKeepsStoredData(t *testing.T) {
	f, sess := newFakeSecret(t)
	loaded := loadSecretYAML(t, sess)
	edited := strings.Replace(loaded, "app: db", "app: db2", 1)
	res, err := applyYAML(sess, edited, loaded, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if f.data["password"] != "c2VjcmV0" || f.data["user"] != "YWRtaW4=" {
		t.Fatalf("saving a label edit changed the secret data: %#v", f.data)
	}
	if f.labels["app"] != "db2" {
		t.Fatalf("label edit not applied: %#v", f.labels)
	}
	if c := res["content"].(string); strings.Contains(c, "c2VjcmV0") || !maskedLine.MatchString(c) {
		t.Fatalf("apply response must stay masked: %q", c)
	}

	withoutData := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: db\n  namespace: default\n  labels:\n    app: db3\n"
	if _, err := applyYAML(sess, withoutData, "", false); err != nil {
		t.Fatalf("apply without data: %v", err)
	}
	if len(f.data) != 2 {
		t.Fatalf("a manifest without data wiped the secret: %#v", f.data)
	}

	current := loadSecretYAML(t, sess)
	changed := regexp.MustCompile(`user: <redacted:[0-9a-f]+>`).ReplaceAllString(current, "user: cm9vdA==")
	changed = maskedLine.ReplaceAllString(changed, "")
	if _, err := applyYAML(sess, changed, current, false); err != nil {
		t.Fatalf("apply changed data: %v", err)
	}
	if f.data["user"] != "cm9vdA==" || f.data["password"] != nil {
		t.Fatalf("explicit data edits not applied: %#v", f.data)
	}
}

func TestYAMLSaveRejectsMalformedOriginal(t *testing.T) {
	f, sess := newFakeSecret(t)
	mine := strings.Replace(loadSecretYAML(t, sess), "app: db", "app: mine", 1)
	f.mu.Lock()
	f.labels = map[string]any{"app": "theirs"}
	f.mu.Unlock()
	if _, err := applyYAML(sess, mine, "kind: [unclosed", false); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("malformed original: err = %v, want invalid input", err)
	}
	if f.labels["app"] != "theirs" {
		t.Fatalf("a malformed original skipped the conflict check: %#v", f.labels)
	}
}

func TestYAMLSaveConflictsWhenObjectChanged(t *testing.T) {
	f, sess := newFakeSecret(t)
	loaded := loadSecretYAML(t, sess)
	mine := strings.Replace(loaded, "app: db", "app: mine", 1)

	f.mu.Lock()
	f.rv = 11
	f.mu.Unlock()
	if _, err := applyYAML(sess, mine, loaded, false); err != nil {
		t.Fatalf("a resourceVersion bump without a content change must not conflict: %v", err)
	}

	f.mu.Lock()
	f.labels = map[string]any{"app": "theirs"}
	f.mu.Unlock()
	_, err := applyYAML(sess, strings.Replace(loaded, "app: db", "app: again", 1), loaded, false)
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("stale save err = %v, want conflict", err)
	}
	if f.labels["app"] != "theirs" {
		t.Fatalf("stale save overwrote a newer change: %#v", f.labels)
	}
	if _, err := applyYAML(sess, mine, loaded, true); err != nil {
		t.Fatalf("forced save: %v", err)
	}
	if f.labels["app"] != "mine" || len(f.data) != 2 {
		t.Fatalf("forced save = labels %#v data %#v", f.labels, f.data)
	}
}

func TestSecretYAMLSaveConflictsWhenAValueChangedOnTheServer(t *testing.T) {
	f, sess := newFakeSecret(t)
	loaded := loadSecretYAML(t, sess)
	if strings.Contains(loaded, "c2VjcmV0") {
		t.Fatalf("the digest must not be the value: %q", loaded)
	}
	f.mu.Lock()
	f.data = map[string]any{"password": "cm90YXRlZA==", "user": "YWRtaW4="}
	f.rv++
	f.mu.Unlock()

	mine := strings.Replace(loaded, "app: db", "app: mine", 1)
	if _, err := applyYAML(sess, mine, loaded, false); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a rotated password must make the stale save a conflict, got %v", err)
	}
	if f.data["password"] != "cm90YXRlZA==" {
		t.Fatalf("a stale save reverted the rotated password: %#v", f.data)
	}

	if _, err := applyYAML(sess, mine, loaded, true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if f.data["password"] != "cm90YXRlZA==" || f.labels["app"] != "mine" {
		t.Fatalf("overwrite must keep the stored values behind masked keys: data=%#v labels=%#v", f.data, f.labels)
	}
}

func TestSecretMaskDigestIsKeyedPerSession(t *testing.T) {
	_, a := newFakeSecret(t)
	_, b := newFakeSecret(t)
	if loadSecretYAML(t, a) == loadSecretYAML(t, b) {
		t.Fatal("two sessions masked the same value identically: the digest is not keyed")
	}
}
