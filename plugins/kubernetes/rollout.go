package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const changeCauseAnnotation = "kubernetes.io/change-cause"

// historyKinds keep a revision history (ReplicaSets for Deployments,
// ControllerRevisions for StatefulSets and DaemonSets).
var historyKinds = map[string]bool{"deployment": true, "statefulset": true, "daemonset": true}

// revision is one entry of a workload's rollout history. patch restores the
// workload's pod template to this revision.
type revision struct {
	number      int64
	name        string
	created     time.Time
	changeCause string
	images      []string
	current     bool
	patch       []byte
}

type workloadRef struct {
	kind, namespace, name string
}

func workloadTarget(rc *plugin.RequestContext) (*Session, workloadRef, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, workloadRef{}, err
	}
	ref := workloadRef{kind: rc.Param("kind"), namespace: rc.Param("namespace"), name: rc.Param("name")}
	if !historyKinds[ref.kind] {
		return nil, workloadRef{}, fmt.Errorf("%w: %q has no rollout history", plugin.ErrInvalidInput, ref.kind)
	}
	if err := validateNamespace(ref.namespace); err != nil {
		return nil, workloadRef{}, err
	}
	if err := validateName(ref.name); err != nil {
		return nil, workloadRef{}, err
	}
	return s, ref, nil
}

// RolloutHistory lists a workload's revisions newest first, like
// `kubectl rollout history`, with the images each one ran.
func RolloutHistory(rc *plugin.RequestContext) (any, error) {
	s, ref, err := workloadTarget(rc)
	if err != nil {
		return nil, err
	}
	revs, err := s.revisions(rc.Ctx, ref)
	if err != nil {
		return nil, err
	}
	rows := make([]Row, 0, len(revs))
	for _, r := range revs {
		rows = append(rows, Row{
			"revision":     r.number,
			"current":      r.current,
			"state":        revisionState(r.current),
			"changeCause":  r.changeCause,
			"images":       strings.Join(r.images, ", "),
			"createdAt":    r.created.UTC().Format(time.RFC3339),
			"source":       r.name,
			"workloadKind": ref.kind,
			"namespace":    ref.namespace,
			"workload":     ref.name,
		})
	}
	return pageRows(rc, rows)
}

func revisionState(current bool) string {
	if current {
		return "Current"
	}
	return "Previous"
}

// RolloutRollback restores the pod template of the requested revision, or of
// the revision before the current one when none is given (rollout undo).
func RolloutRollback(rc *plugin.RequestContext) (any, error) {
	s, ref, err := workloadTarget(rc)
	if err != nil {
		return nil, err
	}
	var want int64
	if v := strings.TrimSpace(rc.Param("revision")); v != "" {
		want, err = strconv.ParseInt(v, 10, 64)
		if err != nil || want <= 0 {
			return nil, fmt.Errorf("%w: revision must be a positive number", plugin.ErrInvalidInput)
		}
	}
	revs, err := s.revisions(rc.Ctx, ref)
	if err != nil {
		return nil, err
	}
	target, err := rollbackTarget(revs, want)
	if err != nil {
		return nil, err
	}
	if err := s.patchWorkload(rc.Ctx, ref, types.StrategicMergePatchType, target.patch); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "revision": target.number}, nil
}

// rollbackTarget picks revision want, or the newest revision older than the
// current one when want is 0.
func rollbackTarget(revs []revision, want int64) (revision, error) {
	var current int64
	for _, r := range revs {
		if r.current {
			current = r.number
		}
	}
	for _, r := range revs {
		switch {
		case want > 0 && r.number == want:
			if r.current {
				return revision{}, fmt.Errorf("%w: revision %d is already the current revision", plugin.ErrInvalidInput, want)
			}
			return r, nil
		case want == 0 && !r.current && (current == 0 || r.number < current):
			return r, nil
		}
	}
	if want > 0 {
		return revision{}, fmt.Errorf("%w: revision %d not found", plugin.ErrNotFound, want)
	}
	return revision{}, fmt.Errorf("%w: no previous revision to roll back to", plugin.ErrNotFound)
}

func (s *Session) revisions(ctx context.Context, ref workloadRef) ([]revision, error) {
	var (
		revs []revision
		err  error
	)
	switch ref.kind {
	case "deployment":
		revs, err = s.deploymentRevisions(ctx, ref)
	default:
		revs, err = s.controllerRevisions(ctx, ref)
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(revs, func(i, j int) bool { return revs[i].number > revs[j].number })
	return revs, nil
}

func (s *Session) deploymentRevisions(ctx context.Context, ref workloadRef) ([]revision, error) {
	dep, err := s.clientset.AppsV1().Deployments(ref.namespace).Get(ctx, ref.name, metav1.GetOptions{})
	if err != nil {
		return nil, apiErr(err)
	}
	sel, err := metav1.LabelSelectorAsSelector(dep.Spec.Selector)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err)
	}
	list, err := s.clientset.AppsV1().ReplicaSets(ref.namespace).List(ctx, metav1.ListOptions{LabelSelector: sel.String()})
	if err != nil {
		return nil, apiErr(err)
	}
	current := revisionOf(dep.Annotations)
	var out []revision
	for i := range list.Items {
		rs := &list.Items[i]
		n := revisionOf(rs.Annotations)
		if n == 0 || !metav1.IsControlledBy(rs, dep) {
			continue
		}
		patch, err := json.Marshal(map[string]any{"spec": map[string]any{"template": rolloutUndoTemplate(rs.Spec.Template)}})
		if err != nil {
			return nil, err
		}
		out = append(out, revision{
			number: n, name: rs.Name, created: rs.CreationTimestamp.Time,
			changeCause: rs.Annotations[changeCauseAnnotation],
			images:      templateImages(rs.Spec.Template), current: n == current, patch: patch,
		})
	}
	return out, nil
}

// controllerRevisions reads StatefulSet and DaemonSet history. Each revision's
// data is already the strategic merge patch that restores its pod template,
// which is what `kubectl rollout undo` applies.
func (s *Session) controllerRevisions(ctx context.Context, ref workloadRef) ([]revision, error) {
	owner, sel, currentName, err := s.revisionOwner(ctx, ref)
	if err != nil {
		return nil, err
	}
	list, err := s.clientset.AppsV1().ControllerRevisions(ref.namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return nil, apiErr(err)
	}
	var out []revision
	var newest int64
	for i := range list.Items {
		cr := &list.Items[i]
		if !metav1.IsControlledBy(cr, owner) {
			continue
		}
		var data struct {
			Spec struct {
				Template corev1.PodTemplateSpec `json:"template"`
			} `json:"spec"`
		}
		_ = json.Unmarshal(cr.Data.Raw, &data)
		out = append(out, revision{
			number: cr.Revision, name: cr.Name, created: cr.CreationTimestamp.Time,
			changeCause: cr.Annotations[changeCauseAnnotation],
			images:      templateImages(data.Spec.Template), patch: cr.Data.Raw,
			current: currentName != "" && cr.Name == currentName,
		})
		newest = max(newest, cr.Revision)
	}
	if currentName == "" {
		for i := range out {
			out[i].current = out[i].number == newest
		}
	}
	return out, nil
}

// revisionOwner returns the workload, its pod selector and, for a StatefulSet,
// the name of the revision it is rolling to. A DaemonSet's current revision is
// its newest one.
func (s *Session) revisionOwner(ctx context.Context, ref workloadRef) (metav1.Object, string, string, error) {
	var (
		owner   metav1.Object
		ls      *metav1.LabelSelector
		current string
	)
	switch ref.kind {
	case "statefulset":
		sts, err := s.clientset.AppsV1().StatefulSets(ref.namespace).Get(ctx, ref.name, metav1.GetOptions{})
		if err != nil {
			return nil, "", "", apiErr(err)
		}
		owner, ls, current = sts, sts.Spec.Selector, sts.Status.UpdateRevision
	case "daemonset":
		ds, err := s.clientset.AppsV1().DaemonSets(ref.namespace).Get(ctx, ref.name, metav1.GetOptions{})
		if err != nil {
			return nil, "", "", apiErr(err)
		}
		owner, ls = ds, ds.Spec.Selector
	default:
		return nil, "", "", fmt.Errorf("%w: %q has no controller revisions", plugin.ErrInvalidInput, ref.kind)
	}
	sel, err := metav1.LabelSelectorAsSelector(ls)
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err)
	}
	return owner, sel.String(), current, nil
}

func templateImages(t corev1.PodTemplateSpec) []string {
	out := make([]string, 0, len(t.Spec.Containers))
	for _, c := range t.Spec.Containers {
		out = append(out, c.Image)
	}
	return out
}

func (s *Session) patchWorkload(ctx context.Context, ref workloadRef, pt types.PatchType, patch []byte) error {
	apps := s.clientset.AppsV1()
	var err error
	switch ref.kind {
	case "deployment":
		_, err = apps.Deployments(ref.namespace).Patch(ctx, ref.name, pt, patch, metav1.PatchOptions{})
	case "statefulset":
		_, err = apps.StatefulSets(ref.namespace).Patch(ctx, ref.name, pt, patch, metav1.PatchOptions{})
	case "daemonset":
		_, err = apps.DaemonSets(ref.namespace).Patch(ctx, ref.name, pt, patch, metav1.PatchOptions{})
	default:
		return fmt.Errorf("%w: %q cannot be rolled back", plugin.ErrInvalidInput, ref.kind)
	}
	return apiErr(err)
}

// PauseRollout and ResumeRollout toggle spec.paused on a Deployment, like
// `kubectl rollout pause|resume`.
func PauseRollout(rc *plugin.RequestContext) (any, error)  { return setPaused(rc, true) }
func ResumeRollout(rc *plugin.RequestContext) (any, error) { return setPaused(rc, false) }

func setPaused(rc *plugin.RequestContext, paused bool) (any, error) {
	if rc.Param("kind") != "deployment" {
		return nil, fmt.Errorf("%w: only Deployments can pause a rollout", plugin.ErrInvalidInput)
	}
	return patchResource(rc, types.MergePatchType, []byte(fmt.Sprintf(`{"spec":{"paused":%t}}`, paused)))
}

// SuspendCronJob and ResumeCronJob toggle spec.suspend on a CronJob.
func SuspendCronJob(rc *plugin.RequestContext) (any, error) { return setSuspended(rc, true) }
func ResumeCronJob(rc *plugin.RequestContext) (any, error)  { return setSuspended(rc, false) }

func setSuspended(rc *plugin.RequestContext, suspend bool) (any, error) {
	if rc.Param("kind") != "cronjob" {
		return nil, fmt.Errorf("%w: only CronJobs can be suspended", plugin.ErrInvalidInput)
	}
	return patchResource(rc, types.MergePatchType, []byte(fmt.Sprintf(`{"spec":{"suspend":%t}}`, suspend)))
}

// CronJobJobs lists the Jobs a CronJob owns, newest first.
func CronJobJobs(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	ns, name := rc.Param("namespace"), rc.Param("name")
	if err := validateNamespace(ns); err != nil {
		return nil, err
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	cj, err := s.clientset.BatchV1().CronJobs(ns).Get(rc.Ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, apiErr(err)
	}
	k, _ := kindByName("job")
	list, err := s.Dynamic().Resource(k.gvr).Namespace(ns).List(rc.Ctx, metav1.ListOptions{})
	if err != nil {
		return nil, apiErr(err)
	}
	owned := list.DeepCopy()
	owned.Items = owned.Items[:0]
	for i := range list.Items {
		for _, o := range list.Items[i].GetOwnerReferences() {
			if o.UID == cj.UID {
				owned.Items = append(owned.Items, list.Items[i])
				break
			}
		}
	}
	rows := mapList(k, owned)
	sortRecentFirst(rows)
	return pageRows(rc, rows)
}
