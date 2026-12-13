package kubernetes

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	permRevealSecrets = "kubernetes.secrets.reveal"
	previewChars      = 120
)

// configKey matches the keys ConfigMaps and Secrets accept.
var configKey = regexp.MustCompile(`^[-._a-zA-Z0-9]{1,253}$`)

// configStore reads and writes the key/value data of one ConfigMap or Secret,
// so the Data tab, value editor and key actions share one implementation.
type configStore struct {
	secret bool
}

var (
	configMapStore = configStore{}
	secretStore    = configStore{secret: true}
)

type configObject struct {
	cm     *corev1.ConfigMap
	secret *corev1.Secret
}

func (c configStore) get(ctx context.Context, s *Session, ns, name string) (configObject, error) {
	if c.secret {
		sec, err := s.clientset.CoreV1().Secrets(ns).Get(ctx, name, metav1.GetOptions{})
		return configObject{secret: sec}, apiErr(err)
	}
	cm, err := s.clientset.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{})
	return configObject{cm: cm}, apiErr(err)
}

func (c configStore) update(ctx context.Context, s *Session, o configObject) error {
	var err error
	if c.secret {
		_, err = s.clientset.CoreV1().Secrets(o.secret.Namespace).Update(ctx, o.secret, metav1.UpdateOptions{})
	} else {
		_, err = s.clientset.CoreV1().ConfigMaps(o.cm.Namespace).Update(ctx, o.cm, metav1.UpdateOptions{})
	}
	return apiErr(err)
}

func (o configObject) resourceVersion() string {
	if o.secret != nil {
		return o.secret.ResourceVersion
	}
	return o.cm.ResourceVersion
}

func (o configObject) setResourceVersion(rv string) {
	if o.secret != nil {
		o.secret.ResourceVersion = rv
	} else {
		o.cm.ResourceVersion = rv
	}
}

// value returns key's raw bytes and whether the key exists.
func (o configObject) value(key string) ([]byte, bool) {
	if o.secret != nil {
		v, ok := o.secret.Data[key]
		return v, ok
	}
	if v, ok := o.cm.Data[key]; ok {
		return []byte(v), true
	}
	v, ok := o.cm.BinaryData[key]
	return v, ok
}

func (o configObject) binary(key string) bool {
	if o.cm != nil {
		_, ok := o.cm.BinaryData[key]
		return ok
	}
	return !utf8.Valid(o.secret.Data[key])
}

func (o configObject) keys() []string {
	var out []string
	if o.secret != nil {
		for k := range o.secret.Data {
			out = append(out, k)
		}
	} else {
		for k := range o.cm.Data {
			out = append(out, k)
		}
		for k := range o.cm.BinaryData {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func (o configObject) set(key string, value []byte) {
	if o.secret != nil {
		if o.secret.Data == nil {
			o.secret.Data = map[string][]byte{}
		}
		o.secret.Data[key] = value
		return
	}
	if o.cm.Data == nil {
		o.cm.Data = map[string]string{}
	}
	o.cm.Data[key] = string(value)
}

func (o configObject) remove(key string) {
	if o.secret != nil {
		delete(o.secret.Data, key)
		return
	}
	delete(o.cm.Data, key)
	delete(o.cm.BinaryData, key)
}

func configTarget(rc *plugin.RequestContext) (*Session, string, string, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, "", "", err
	}
	ns, name := rc.Param("namespace"), rc.Param("name")
	if err := validateNamespace(ns); err != nil {
		return nil, "", "", err
	}
	if err := validateName(name); err != nil {
		return nil, "", "", err
	}
	return s, ns, name, nil
}

func validateConfigKey(key string) error {
	if !configKey.MatchString(key) {
		return fmt.Errorf("%w: keys use letters, digits, '-', '_' or '.'", plugin.ErrInvalidInput)
	}
	return nil
}

// keys lists the object's keys with their size. Secret rows never carry a value;
// ConfigMap rows carry a short preview of text values.
func (c configStore) keys(rc *plugin.RequestContext) (any, error) {
	s, ns, name, err := configTarget(rc)
	if err != nil {
		return nil, err
	}
	o, err := c.get(rc.Ctx, s, ns, name)
	if err != nil {
		return nil, err
	}
	rows := []Row{}
	for _, key := range o.keys() {
		v, _ := o.value(key)
		row := Row{"key": key, "size": int64(len(v)), "binary": o.binary(key), "namespace": ns, "name": name, "resourceVersion": o.resourceVersion()}
		if !c.secret && !o.binary(key) {
			row["preview"] = preview(string(v))
		}
		rows = append(rows, row)
	}
	return pageRows(rc, rows)
}

func preview(v string) string {
	line, _, more := strings.Cut(v, "\n")
	if r := []rune(line); len(r) > previewChars {
		return string(r[:previewChars]) + "…"
	}
	if more {
		return line + " …"
	}
	return line
}

// value returns one key's text for the editor. Binary values are not editable
// as text, so they come back base64-encoded and read-only.
func (c configStore) value(rc *plugin.RequestContext) (any, error) {
	s, ns, name, err := configTarget(rc)
	if err != nil {
		return nil, err
	}
	key := rc.Param("key")
	if err := validateConfigKey(key); err != nil {
		return nil, err
	}
	o, err := c.get(rc.Ctx, s, ns, name)
	if err != nil {
		return nil, err
	}
	v, ok := o.value(key)
	if !ok {
		return nil, fmt.Errorf("%w: key %q not found", plugin.ErrNotFound, key)
	}
	if o.binary(key) {
		return base64.StdEncoding.EncodeToString(v), nil
	}
	return string(v), nil
}

type configValueRequest struct {
	Content  string  `json:"content"`
	Original *string `json:"original"`
	Force    bool    `json:"force"`
}

// setValue saves one key from the editor, refusing to overwrite a value that
// changed since it was loaded unless forced.
func (c configStore) setValue(rc *plugin.RequestContext) (any, error) {
	var req configValueRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	s, ns, name, err := configTarget(rc)
	if err != nil {
		return nil, err
	}
	key := rc.Param("key")
	if err := validateConfigKey(key); err != nil {
		return nil, err
	}
	o, err := c.get(rc.Ctx, s, ns, name)
	if err != nil {
		return nil, err
	}
	current, ok := o.value(key)
	if !ok {
		return nil, fmt.Errorf("%w: key %q not found", plugin.ErrNotFound, key)
	}
	if o.binary(key) {
		return nil, fmt.Errorf("%w: %q holds binary data; edit it through the YAML tab", plugin.ErrInvalidInput, key)
	}
	if err := c.checkUnchanged(rc, o, key, current, req); err != nil {
		return nil, err
	}
	o.set(key, []byte(req.Content))
	if err := c.update(rc.Ctx, s, o); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "content": req.Content}, nil
}

// checkUnchanged refuses a save over a concurrent change. A Secret is checked
// on the resourceVersion its editor loaded, never on a client-sent value, so
// the save route cannot confirm a guessed secret; the API server enforces the
// same version on update. ConfigMap values are visible anyway and compare
// directly, so edits to other keys don't conflict.
func (c configStore) checkUnchanged(rc *plugin.RequestContext, o configObject, key string, current []byte, req configValueRequest) error {
	if req.Force {
		return nil
	}
	changed := fmt.Errorf("%w: %q changed on the server since you loaded it", plugin.ErrConflict, key)
	if !c.secret {
		if req.Original != nil && *req.Original != string(current) {
			return changed
		}
		return nil
	}
	rv := rc.Param("resourceVersion")
	if rv == "" {
		return fmt.Errorf("%w: resourceVersion is required", plugin.ErrInvalidInput)
	}
	if rv != o.resourceVersion() {
		return changed
	}
	o.setResourceVersion(rv)
	return nil
}

type configAddRequest struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (c configStore) addKey(rc *plugin.RequestContext) (any, error) {
	var req configAddRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if err := validateConfigKey(req.Key); err != nil {
		return nil, err
	}
	s, ns, name, err := configTarget(rc)
	if err != nil {
		return nil, err
	}
	o, err := c.get(rc.Ctx, s, ns, name)
	if err != nil {
		return nil, err
	}
	if _, exists := o.value(req.Key); exists {
		return nil, fmt.Errorf("%w: key %q already exists", plugin.ErrAlreadyExists, req.Key)
	}
	o.set(req.Key, []byte(req.Value))
	if err := c.update(rc.Ctx, s, o); err != nil {
		return nil, err
	}
	return okResult(), nil
}

func (c configStore) removeKey(rc *plugin.RequestContext) (any, error) {
	s, ns, name, err := configTarget(rc)
	if err != nil {
		return nil, err
	}
	key := rc.Param("key")
	if err := validateConfigKey(key); err != nil {
		return nil, err
	}
	o, err := c.get(rc.Ctx, s, ns, name)
	if err != nil {
		return nil, err
	}
	if _, ok := o.value(key); !ok {
		return nil, fmt.Errorf("%w: key %q not found", plugin.ErrNotFound, key)
	}
	o.remove(key)
	if err := c.update(rc.Ctx, s, o); err != nil {
		return nil, err
	}
	return okResult(), nil
}

func configDataRoutes() []plugin.Route {
	type spec struct {
		prefix, path string
		store        configStore
		readPerm     string
		readRisk     plugin.RiskLevel
		// Editing a Secret starts from its revealed value, so saving needs the
		// same grant as revealing.
		setPerm string
		setRisk plugin.RiskLevel
	}
	var out []plugin.Route
	for _, sp := range []spec{
		{"kubernetes.configmap", "/configmaps", configMapStore, permRead, plugin.RiskSafe, permWrite, plugin.RiskWrite},
		{"kubernetes.secret", "/secrets", secretStore, permRevealSecrets, plugin.RiskPrivileged, permRevealSecrets, plugin.RiskPrivileged},
	} {
		valueID := sp.prefix + ".value"
		if sp.store.secret {
			valueID = sp.prefix + ".reveal"
		}
		out = append(out,
			plugin.Route{ID: sp.prefix + ".keys", Method: plugin.MethodGet, Path: sp.path + "/keys", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: sp.prefix + ".keys", Handle: sp.store.keys},
			plugin.Route{ID: valueID, Method: plugin.MethodGet, Path: sp.path + "/value", Permission: sp.readPerm, Risk: sp.readRisk, RevealsSecret: sp.store.secret, AuditEvent: valueID, Handle: sp.store.value},
			plugin.Route{ID: sp.prefix + ".value.set", Method: plugin.MethodPut, Path: sp.path + "/value", Permission: sp.setPerm, Risk: sp.setRisk, AuditEvent: sp.prefix + ".value.set", Handle: sp.store.setValue},
			plugin.Route{ID: sp.prefix + ".key.add", Method: plugin.MethodPost, Path: sp.path + "/keys", Permission: permWrite, Risk: plugin.RiskWrite, AuditEvent: sp.prefix + ".key.add", Input: addKeySchema(sp.store.secret), Handle: sp.store.addKey},
			plugin.Route{ID: sp.prefix + ".key.remove", Method: plugin.MethodDelete, Path: sp.path + "/keys", Permission: permWrite, Risk: plugin.RiskDestructive, AuditEvent: sp.prefix + ".key.remove", Handle: sp.store.removeKey},
		)
	}
	return out
}

func addKeySchema(secret bool) *plugin.Schema {
	value := plugin.Field{Key: "value", Label: "Value", Type: plugin.FieldTextarea}
	if secret {
		value.Type = plugin.FieldPassword
		value.Secret = true
		value.Help = "Stored base64-encoded by Kubernetes; never shown again unless revealed."
	}
	return &plugin.Schema{Groups: []plugin.Group{{
		Name: "Data",
		Fields: []plugin.Field{
			{Key: "key", Label: "Key", Type: plugin.FieldText, Required: true, Help: "Letters, digits, '-', '_' or '.'."},
			value,
		},
	}}}
}
