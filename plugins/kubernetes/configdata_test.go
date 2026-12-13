package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func configFixtures() (*corev1.ConfigMap, *corev1.Secret) {
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "live"},
		Data:       map[string]string{"greeting": "héllo\nsecond line", "b": "x"},
		BinaryData: map[string][]byte{"blob": {0xff, 0x00}},
	}
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "live"},
		Data:       map[string][]byte{"password": []byte("s3cret"), "cert": {0xff, 0xfe}},
	}
	return cm, sec
}

func keyParams(key string) map[string]string {
	return map[string]string{"namespace": "live", "name": "app", "key": key}
}

func body(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSecretKeysNeverCarryValues(t *testing.T) {
	cm, sec := configFixtures()
	s, _, _ := fakeSession(t, cm, sec)
	out, err := callRoute(t, s, secretStore.keys, keyParams(""), nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := pageItems(t, out)
	if len(rows) != 2 || rows[0]["key"] != "cert" || rows[0]["binary"] != true || rows[1]["size"] != int64(6) {
		t.Fatalf("rows = %v", rows)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "s3cret") || strings.Contains(string(raw), "czNjcmV0") {
		t.Fatalf("secret rows leak a value: %s", raw)
	}
}

func TestConfigMapKeysPreviewTextValues(t *testing.T) {
	cm, sec := configFixtures()
	s, _, _ := fakeSession(t, cm, sec)
	out, err := callRoute(t, s, configMapStore.keys, keyParams(""), nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := pageItems(t, out)
	if len(rows) != 3 {
		t.Fatalf("rows = %v", rows)
	}
	byKey := map[string]Row{}
	for _, r := range rows {
		byKey[r["key"].(string)] = r
	}
	if byKey["greeting"]["preview"] != "héllo …" || byKey["blob"]["binary"] != true || byKey["blob"]["preview"] != nil {
		t.Fatalf("rows = %v", rows)
	}
}

func TestRevealAndEditASecretValue(t *testing.T) {
	cm, sec := configFixtures()
	s, cs, _ := fakeSession(t, cm, sec)
	got, err := callRoute(t, s, secretStore.value, keyParams("password"), nil)
	if err != nil || got != "s3cret" {
		t.Fatalf("reveal = %v, %v", got, err)
	}
	if got, _ := callRoute(t, s, secretStore.value, keyParams("cert"), nil); got != "//4=" {
		t.Fatalf("binary reveal = %v, want base64", got)
	}

	stale := "old"
	if _, err := callRoute(t, s, secretStore.setValue, keyParams("password"), body(t, map[string]any{"content": "new", "original": stale})); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("stale save: err = %v, want ErrConflict", err)
	}
	orig := "s3cret"
	res, err := callRoute(t, s, secretStore.setValue, keyParams("password"), body(t, map[string]any{"content": "n3w", "original": orig}))
	if err != nil || res.(map[string]any)["content"] != "n3w" {
		t.Fatalf("save = %v, %v", res, err)
	}
	stored, _ := cs.CoreV1().Secrets("live").Get(context.Background(), "app", metav1.GetOptions{})
	if string(stored.Data["password"]) != "n3w" || string(stored.Data["cert"]) != "\xff\xfe" {
		t.Fatalf("stored = %v", stored.Data)
	}
	if _, err := callRoute(t, s, secretStore.setValue, keyParams("password"), body(t, map[string]any{"content": "forced", "original": stale, "force": true})); err != nil {
		t.Fatalf("forced save: %v", err)
	}
	if _, err := callRoute(t, s, secretStore.setValue, keyParams("cert"), body(t, map[string]any{"content": "x"})); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("binary save: err = %v", err)
	}
}

func TestAddAndRemoveConfigMapKeys(t *testing.T) {
	cm, sec := configFixtures()
	s, cs, _ := fakeSession(t, cm, sec)
	params := keyParams("")
	if _, err := callRoute(t, s, configMapStore.addKey, params, body(t, map[string]any{"key": "new.key", "value": "v"})); err != nil {
		t.Fatal(err)
	}
	if _, err := callRoute(t, s, configMapStore.addKey, params, body(t, map[string]any{"key": "b", "value": "v"})); !errors.Is(err, plugin.ErrAlreadyExists) {
		t.Fatalf("duplicate: err = %v", err)
	}
	if _, err := callRoute(t, s, configMapStore.addKey, params, body(t, map[string]any{"key": "bad key", "value": "v"})); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("bad key: err = %v", err)
	}
	if _, err := callRoute(t, s, configMapStore.removeKey, keyParams("blob"), nil); err != nil {
		t.Fatal(err)
	}
	got, _ := cs.CoreV1().ConfigMaps("live").Get(context.Background(), "app", metav1.GetOptions{})
	if got.Data["new.key"] != "v" || got.BinaryData["blob"] != nil || got.Data["greeting"] == "" {
		t.Fatalf("configmap = %v / %v", got.Data, got.BinaryData)
	}
}

func TestSecretRevealIsPrivilegedAndAudited(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range Routes() {
		routes[r.ID] = r
	}
	reveal := routes["kubernetes.secret.reveal"]
	if !reveal.RevealsSecret || reveal.Risk != plugin.RiskPrivileged || reveal.Permission != permRevealSecrets || reveal.AuditEvent == "" {
		t.Fatalf("reveal route = %+v", reveal)
	}
	if routes["kubernetes.secret.keys"].Permission != permRead {
		t.Fatal("listing keys must only need read")
	}
	actions := projectedActions()
	if a := actions["kubernetes.secret.edit"]; !a.RequiresConfirm || a.RouteID != "kubernetes.secret.reveal" || a.Open != plugin.OpenDialog {
		t.Fatalf("reveal action = %+v", a)
	}
	for _, name := range []string{"configmap", "secret"} {
		k, _ := kindByName(name)
		if len(k.detailTabs) != 1 || k.detailTabs[0].Key != "data" {
			t.Errorf("%s has no Data tab", name)
		}
	}
}
