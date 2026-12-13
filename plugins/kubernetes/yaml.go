package kubernetes

import (
	"errors"
	"fmt"
	"io"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// GetYAML returns a resource as editable YAML (server-managed fields stripped).
func GetYAML(rc *plugin.RequestContext) (any, error) {
	s, k, name, err := resourceTarget(rc)
	if err != nil {
		return nil, err
	}
	o, err := s.get(rc, k, name)
	if err != nil {
		return nil, apiErr(err)
	}
	return editableYAML(o, s.masker(k.redact))
}

// editableYAML renders an object for the editor: server-managed fields are
// stripped and, with a masker, values are masked but keys kept. A masked value
// is not valid base64, so it is never mistaken for a real one; on save it means
// "keep the stored value".
func editableYAML(o *unstructured.Unstructured, m *secretMasker) (string, error) {
	cleanForEdit(o)
	if m != nil {
		maskData(o, m)
	}
	return toYAML(o)
}

func maskData(o *unstructured.Unstructured, m *secretMasker) {
	unstructured.RemoveNestedField(o.Object, "stringData")
	data, found, _ := unstructured.NestedMap(o.Object, "data")
	if !found {
		return
	}
	for key, value := range data {
		data[key] = m.mask(value)
	}
	_ = unstructured.SetNestedMap(o.Object, data, "data")
}

// restoreMaskedData puts the stored values back for masked keys. A manifest
// without a data field keeps every stored value, so saving metadata edits can
// never wipe a Secret; a key removed from data is deleted on purpose.
func restoreMaskedData(o, live *unstructured.Unstructured) error {
	liveData, _, _ := unstructured.NestedMap(live.Object, "data")
	data, found, err := unstructured.NestedMap(o.Object, "data")
	if err != nil {
		return fmt.Errorf("%w: data must be a map of base64 values", plugin.ErrInvalidInput)
	}
	if !found {
		if liveData != nil {
			_ = unstructured.SetNestedMap(o.Object, liveData, "data")
		}
		return nil
	}
	for key, value := range data {
		if !isMasked(value) {
			continue
		}
		stored, ok := liveData[key]
		if !ok {
			return fmt.Errorf("%w: data.%s has no stored value; enter a base64 value", plugin.ErrInvalidInput, key)
		}
		data[key] = stored
	}
	return unstructured.SetNestedMap(o.Object, data, "data")
}

// cleanForEdit strips server-managed and cluster-assigned fields so the manifest
// round-trips cleanly. resourceVersion is dropped too: status-only updates bump
// it constantly, so concurrency is checked against the loaded content instead.
func cleanForEdit(o *unstructured.Unstructured) {
	for _, path := range [][]string{
		{"metadata", "resourceVersion"},
		{"metadata", "uid"},
		{"metadata", "creationTimestamp"},
		{"metadata", "generation"},
		{"metadata", "selfLink"},
		{"metadata", "managedFields"},
		{"status"},
	} {
		unstructured.RemoveNestedField(o.Object, path...)
	}
	annotations, _, _ := unstructured.NestedMap(o.Object, "metadata", "annotations")
	if annotations == nil {
		return
	}
	delete(annotations, "kubectl.kubernetes.io/last-applied-configuration")
	if len(annotations) == 0 {
		unstructured.RemoveNestedField(o.Object, "metadata", "annotations")
		return
	}
	_ = unstructured.SetNestedMap(o.Object, annotations, "metadata", "annotations")
}

func toYAML(o *unstructured.Unstructured) (string, error) {
	out, err := yaml.Marshal(o.Object)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// TemplateYAML builds a starter manifest for a kind, derived dynamically from the
// resolved GroupVersionKind (and the scoped namespace) — never a hardcoded blob.
func TemplateYAML(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	k, err := resolveKind(s, rc.Param("kind"))
	if err != nil {
		return nil, err
	}
	gvk, err := s.Mapper().KindFor(k.gvr)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve kind: %w", plugin.ErrUnavailable, err)
	}
	meta := map[string]any{"name": "example"}
	if k.namespaced {
		ns := rc.Param("namespace")
		if ns == "" {
			ns = s.defaultNS
		}
		if ns == "" {
			ns = "default"
		}
		meta["namespace"] = ns
	}
	body := obj{"spec": obj{}}
	if isCRD(k) {
		if sk, ok := crdSkeleton(rc, s, k.gvr); ok {
			body = sk
		}
	}
	body["apiVersion"] = gvk.GroupVersion().String()
	body["kind"] = gvk.Kind
	body["metadata"] = meta
	delete(body, "status")
	out, err := yaml.Marshal(body)
	if err != nil {
		return nil, err
	}
	return string(out), nil
}

// ApplyRequest is the code_editor save body, optionally a dry-run. Original is
// the content the editor loaded: an object that changed on the server since is
// not overwritten unless Force is set.
type ApplyRequest struct {
	Content  string `json:"content"`
	Original string `json:"original"`
	DryRun   bool   `json:"dryRun"`
	Force    bool   `json:"force"`
}

// ApplyYAML server-side-applies one or more manifests (a multi-document YAML
// stream, like `kubectl apply -f`). Each document's GVK/namespace come from the
// document; the RESTMapper resolves the resource. Documents apply in order; an
// error stops the run, leaving earlier documents applied.
func ApplyYAML(rc *plugin.RequestContext) (any, error) {
	var req ApplyRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	docs, err := decodeManifests(req.Content)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, fmt.Errorf("%w: no manifests found", plugin.ErrInvalidInput)
	}

	var originals []map[string]any
	if req.Original != "" && !req.Force {
		if originals, err = decodeManifests(req.Original); err != nil {
			return nil, fmt.Errorf("%w: the loaded manifest could not be read: %w", plugin.ErrInvalidInput, err)
		}
	}
	results := make([]map[string]any, 0, len(docs))
	for _, doc := range docs {
		o := &unstructured.Unstructured{Object: doc}
		res, err := s.applyManifest(rc, o, matchingManifest(originals, o), req.DryRun)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	if len(results) == 1 {
		return results[0], nil
	}
	// Join the canonical documents so the editor's RefreshField resets to the whole
	// applied manifest (and a multi-doc dry-run can still diff).
	parts := make([]string, 0, len(results))
	for _, r := range results {
		if c, ok := r["content"].(string); ok {
			parts = append(parts, c)
		}
	}
	return map[string]any{
		"ok": true, "dryRun": req.DryRun, "count": len(results),
		"applied": results,
		"content": strings.Join(parts, "---\n"),
	}, nil
}

// decodeManifests splits a YAML/JSON stream into its documents, skipping blanks.
func decodeManifests(content string) ([]map[string]any, error) {
	dec := utilyaml.NewYAMLOrJSONDecoder(strings.NewReader(content), 4096)
	var docs []map[string]any
	for {
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				return docs, nil
			}
			return nil, fmt.Errorf("%w: parse YAML: %w", plugin.ErrInvalidInput, err)
		}
		if len(doc) > 0 {
			docs = append(docs, doc)
		}
	}
}

// applyManifest server-side-applies a single object, defaulting a namespaced
// object's namespace to the connection default.
func (s *Session) applyManifest(rc *plugin.RequestContext, o, original *unstructured.Unstructured, dryRun bool) (map[string]any, error) {
	gvk := o.GroupVersionKind()
	if gvk.Kind == "" || o.GetName() == "" {
		return nil, fmt.Errorf("%w: document needs apiVersion, kind, and metadata.name", plugin.ErrInvalidInput)
	}
	mapping, err := s.Mapper().RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, apiErr(err)
	}
	ri := s.Dynamic().Resource(mapping.Resource)
	target := ri.Namespace(o.GetNamespace())
	if mapping.Scope.Name() != meta.RESTScopeNameNamespace {
		target = ri
	} else if o.GetNamespace() == "" {
		ns := s.defaultNS
		if ns == "" {
			ns = "default"
		}
		o.SetNamespace(ns)
		target = ri.Namespace(ns)
	}

	redact := redactedKind(gvk.GroupKind())
	if original != nil && original.GetNamespace() == "" {
		original.SetNamespace(o.GetNamespace())
	}
	applied, err := s.replaceOrCreate(rc, target, o, original, dryRun, redact)
	if err != nil {
		return nil, apiErr(err)
	}
	content, err := editableYAML(applied, s.masker(redact))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":        true,
		"kind":      gvk.Kind,
		"name":      applied.GetName(),
		"namespace": applied.GetNamespace(),
		"dryRun":    dryRun,
		"content":   content,
	}, nil
}

func redactedKind(gk schema.GroupKind) bool {
	return gk.Group == "" && gk.Kind == "Secret"
}

// matchingManifest finds the loaded document describing the same object.
func matchingManifest(docs []map[string]any, o *unstructured.Unstructured) *unstructured.Unstructured {
	for _, doc := range docs {
		candidate := &unstructured.Unstructured{Object: doc}
		if candidate.GetKind() == o.GetKind() && candidate.GetAPIVersion() == o.GetAPIVersion() &&
			candidate.GetName() == o.GetName() && (candidate.GetNamespace() == "" || candidate.GetNamespace() == o.GetNamespace()) {
			return candidate
		}
	}
	return nil
}

// changedSince reports whether the live object differs from what the editor
// loaded, ignoring the fields the editor never shows (status, resourceVersion).
// A Secret's original carries its values only as masked digests, so it is
// compared as loaded rather than masked again.
func changedSince(live, original *unstructured.Unstructured, m *secretMasker) bool {
	liveText, err := editableYAML(live.DeepCopy(), m)
	if err != nil {
		return true
	}
	o := original.DeepCopy()
	cleanForEdit(o)
	if m != nil {
		unstructured.RemoveNestedField(o.Object, "stringData")
	}
	originalText, err := toYAML(o)
	if err != nil {
		return true
	}
	return liveText != originalText
}

// replaceOrCreate matches kubectl edit/replace semantics: Update the existing
// object with a freshly read resourceVersion (retrying once on a conflict), or
// Create a new one. With the loaded original, a live object that changed in the
// meantime is a conflict instead of being silently overwritten. Full-object
// replace avoids server-side apply's associative-list merge, which can
// synthesize duplicates (e.g. a renamed Service port).
func (s *Session) replaceOrCreate(rc *plugin.RequestContext, target dynamic.ResourceInterface, o, original *unstructured.Unstructured, dryRun, redact bool) (*unstructured.Unstructured, error) {
	var dry []string
	if dryRun {
		dry = []string{metav1.DryRunAll}
	}
	o.SetResourceVersion("")
	live, err := target.Get(rc.Ctx, o.GetName(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		if redact {
			if err := rejectMasked(o); err != nil {
				return nil, err
			}
		}
		return target.Create(rc.Ctx, o, metav1.CreateOptions{DryRun: dry})
	}
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		if original != nil && changedSince(live, original, s.masker(redact)) {
			return nil, fmt.Errorf("%w: %s %q changed on the server since it was loaded; reload it, compare, or overwrite", plugin.ErrConflict, live.GetKind(), o.GetName())
		}
		next := o.DeepCopy()
		if redact {
			if err := restoreMaskedData(next, live); err != nil {
				return nil, err
			}
		}
		next.SetResourceVersion(live.GetResourceVersion())
		applied, err := target.Update(rc.Ctx, next, metav1.UpdateOptions{DryRun: dry})
		if !apierrors.IsConflict(err) || attempt > 0 {
			return applied, err
		}
		if live, err = target.Get(rc.Ctx, o.GetName(), metav1.GetOptions{}); err != nil {
			return nil, err
		}
	}
}

func rejectMasked(o *unstructured.Unstructured) error {
	data, _, _ := unstructured.NestedMap(o.Object, "data")
	for key, value := range data {
		if isMasked(value) {
			return fmt.Errorf("%w: data.%s has no stored value; enter a base64 value", plugin.ErrInvalidInput, key)
		}
	}
	return nil
}
