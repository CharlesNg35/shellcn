package kubernetes

import (
	"fmt"
	"time"

	"k8s.io/client-go/rest"
	"k8s.io/kubectl/pkg/describe"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// describeTimeout bounds every apiserver call of one describe: kubectl's
// describers take no context, so the client's timeout is the only bound.
const describeTimeout = 20 * time.Second

const describeChunkSize = 500

// DescribeResource renders an object as `kubectl describe` does, with its
// related objects and events. Secrets list their keys and sizes, never values.
func DescribeResource(rc *plugin.RequestContext) (any, error) {
	s, k, name, err := resourceTarget(rc)
	if err != nil {
		return nil, err
	}
	d, err := s.describerFor(k)
	if err != nil {
		return nil, err
	}
	ns := ""
	if k.namespaced {
		ns = rc.Param("namespace")
	}
	out, err := d.Describe(ns, name, describe.DescriberSettings{ShowEvents: true, ChunkSize: describeChunkSize})
	if err != nil {
		return nil, apiErr(err)
	}
	return out, nil
}

// describerFor picks kubectl's describer for a kind, falling back to the
// generic one (custom resources) except for kinds whose data stays hidden.
func (s *Session) describerFor(k kind) (describe.ResourceDescriber, error) {
	gvk, err := s.mapper.KindFor(k.gvr)
	if err != nil {
		return nil, apiErr(err)
	}
	cfg := rest.CopyConfig(s.rest)
	cfg.Timeout = describeTimeout
	if d, ok := describe.DescriberFor(gvk.GroupKind(), cfg); ok {
		return d, nil
	}
	if k.redact {
		return nil, fmt.Errorf("%w: %s cannot be described without showing its data", plugin.ErrNotSupported, k.title)
	}
	mapping, err := s.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, apiErr(err)
	}
	if d, ok := describe.GenericDescriberFor(mapping, cfg); ok {
		return d, nil
	}
	return nil, fmt.Errorf("%w: %s cannot be described", plugin.ErrNotSupported, k.title)
}

func describeTab(params map[string]string) plugin.Panel {
	return plugin.Panel{
		Key: "describe", Label: "Describe", Icon: plugin.Lucide("file-text"), Type: plugin.PanelCodeEditor,
		Source: &plugin.DataSource{RouteID: "kubernetes.resource.describe", Params: params},
	}
}
