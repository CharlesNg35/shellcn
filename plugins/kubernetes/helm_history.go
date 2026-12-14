package kubernetes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/metadata"
	"sigs.k8s.io/yaml"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// helmHistoryLimit bounds how many revisions one history listing decodes;
// Helm itself keeps ten by default.
const helmHistoryLimit = 50

// helmRevisions lists every stored revision of one release, newest first.
func (s *Session) helmRevisions(ctx context.Context, ns, release string) ([]helmRevision, error) {
	client, err := metadata.NewForConfig(s.rest)
	if err != nil {
		return nil, err
	}
	list, err := client.Resource(secretsGVR).Namespace(ns).List(ctx, metav1.ListOptions{
		LabelSelector: helmOwnerSelector + ",name=" + release,
		Limit:         helmSecretWindow,
	})
	if err != nil {
		return nil, apiErr(err)
	}
	var revs []helmRevision
	for i := range list.Items {
		if rev, ok := helmRevisionOf(list.Items[i]); ok && rev.release == release {
			revs = append(revs, rev)
		}
	}
	slices.SortFunc(revs, func(a, b helmRevision) int { return cmp.Compare(b.version, a.version) })
	return revs, nil
}

// helmTarget reads the release a route acts on; both are required because a
// release name is only unique within its namespace.
func helmTarget(rc *plugin.RequestContext) (s *Session, ns, name string, err error) {
	if s, err = sess(rc); err != nil {
		return nil, "", "", err
	}
	ns, name = strings.TrimSpace(rc.Param("namespace")), strings.TrimSpace(rc.Param("name"))
	if ns == "" || name == "" {
		return nil, "", "", fmt.Errorf("%w: namespace and name are required", plugin.ErrInvalidInput)
	}
	return s, ns, name, nil
}

// HelmHistory lists a release's revisions, newest first, as `helm history` does.
func HelmHistory(rc *plugin.RequestContext) (any, error) {
	s, ns, name, err := helmTarget(rc)
	if err != nil {
		return nil, err
	}
	revs, err := s.helmRevisions(rc.Ctx, ns, name)
	if err != nil {
		return nil, err
	}
	if len(revs) == 0 {
		return nil, plugin.ErrNotFound
	}
	revs = revs[:min(len(revs), helmHistoryLimit)]
	rows := make([]Row, 0, len(revs))
	for i, rev := range revs {
		row := Row{
			"release":   name,
			"namespace": ns,
			"revision":  int64(rev.version),
			"status":    rev.status,
			"current":   i == 0,
		}
		if rel, err := s.helmReleaseAt(rc.Ctx, rev); err == nil {
			row["status"] = rel.Info.Status
			row["chart"] = rel.Chart.Metadata.Name + "-" + rel.Chart.Metadata.Version
			row["appVersion"] = rel.Chart.Metadata.AppVersion
			row["updatedAt"] = rel.Info.LastDeployed
			row["description"] = rel.Info.Description
		}
		rows = append(rows, row)
	}
	return pageSlice(rc, rows, true)
}

// HelmValues returns the user-supplied values of a release's current revision
// as YAML, as `helm get values` does.
func HelmValues(rc *plugin.RequestContext) (any, error) {
	return helmValues(rc, false)
}

// HelmValuesReveal is HelmValues with nothing masked; its route is privileged
// and audited like a Secret reveal.
func HelmValuesReveal(rc *plugin.RequestContext) (any, error) {
	return helmValues(rc, true)
}

func helmValues(rc *plugin.RequestContext, reveal bool) (any, error) {
	s, ns, name, err := helmTarget(rc)
	if err != nil {
		return nil, err
	}
	revs, err := s.helmRevisions(rc.Ctx, ns, name)
	if err != nil {
		return nil, err
	}
	if len(revs) == 0 {
		return nil, plugin.ErrNotFound
	}
	rel, err := s.helmReleaseAt(rc.Ctx, revs[0])
	if err != nil {
		return nil, err
	}
	if len(rel.Config) == 0 {
		return "# No user-supplied values: the chart's defaults apply.\n", nil
	}
	values, masked := any(rel.Config), 0
	if !reveal {
		values, masked = maskSecretValues(rel.Config)
	}
	out, err := yaml.Marshal(values)
	if err != nil {
		return nil, err
	}
	if masked > 0 {
		return helmMaskedNote + string(out), nil
	}
	return string(out), nil
}
