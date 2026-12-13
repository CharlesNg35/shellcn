package kubernetes

import (
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// controllerLink resolves the owner reference marked controller (Lens's
// "Controlled by") to a navigable ref when ShellCN manages its kind.
func controllerLink(o obj) (string, plugin.ResourceIdentity, bool) {
	for _, raw := range slice(o, "metadata", "ownerReferences") {
		ref, ok := raw.(obj)
		if !ok || !boolField(ref, "controller") {
			continue
		}
		ownerKind, name := str(ref, "kind"), str(ref, "name")
		label := ownerKind + "/" + name
		k, known := kindByName(strings.ToLower(ownerKind))
		if !known || name == "" {
			return label, plugin.ResourceIdentity{}, false
		}
		id := plugin.ResourceIdentity{Kind: k.name, Name: name, UID: str(ref, "uid")}
		if k.namespaced {
			id.Namespace = refNS(o)
		}
		return label, id, true
	}
	return "", plugin.ResourceIdentity{}, false
}

// nodeLink looks the pod's node up for its UID, which keys the node's detail
// tab; a node the user cannot read stays plain text.
func nodeLink(rc *plugin.RequestContext, s *Session, name string) (plugin.ResourceIdentity, bool) {
	k, ok := kindByName("node")
	if !ok || name == "" {
		return plugin.ResourceIdentity{}, false
	}
	n, err := s.get(rc, k, name)
	if err != nil {
		return plugin.ResourceIdentity{}, false
	}
	return plugin.ResourceIdentity{Kind: k.name, Name: name, UID: string(n.GetUID())}, true
}

func addLink(row Row, key string, id plugin.ResourceIdentity) {
	links, _ := row[plugin.RowLinks].(map[string]plugin.ResourceIdentity)
	if links == nil {
		links = map[string]plugin.ResourceIdentity{}
		row[plugin.RowLinks] = links
	}
	links[key] = id
}

func linkNode(row Row, k kind, lookup func(string) (plugin.ResourceIdentity, bool)) {
	node, _ := row["node"].(string)
	if k.name != "pod" || node == "" {
		return
	}
	if id, ok := lookup(node); ok {
		addLink(row, "node", id)
	}
}

// memoNodeLinks resolves each node once per watch: pod frames arrive often and
// a pod rarely changes node.
func memoNodeLinks(rc *plugin.RequestContext, s *Session) func(string) (plugin.ResourceIdentity, bool) {
	type hit struct {
		id plugin.ResourceIdentity
		ok bool
	}
	seen := map[string]hit{}
	return func(name string) (plugin.ResourceIdentity, bool) {
		if h, done := seen[name]; done {
			return h.id, h.ok
		}
		id, ok := nodeLink(rc, s, name)
		seen[name] = hit{id, ok}
		return id, ok
	}
}

// kindRow is a list or watch row: the common cells, the kind's own cells and
// the links between objects ShellCN can open.
func kindRow(k kind, o obj) Row {
	row := commonRow(o)
	if k.extra != nil {
		for key, val := range k.extra(o) {
			row[key] = val
		}
	}
	if k.name == "event" {
		linkInvolvedObject(row, o)
	}
	return row
}

// linkInvolvedObject makes an event's Object cell open the object it is about.
func linkInvolvedObject(row Row, o obj) {
	involvedKind, name := str(o, "involvedObject", "kind"), str(o, "involvedObject", "name")
	k, known := kindByName(strings.ToLower(involvedKind))
	if !known || name == "" || apiGroup(str(o, "involvedObject", "apiVersion")) != k.gvr.Group {
		return
	}
	id := plugin.ResourceIdentity{Kind: k.name, Name: name, UID: str(o, "involvedObject", "uid")}
	if k.namespaced {
		id.Namespace = str(o, "involvedObject", "namespace")
	}
	addLink(row, "object", id)
}

// apiGroup is the group of an apiVersion: "apps/v1" is "apps", "v1" the core
// group "". A custom resource whose Kind matches a built-in one (a Knative
// Service) must not link to the built-in object of the same name.
func apiGroup(apiVersion string) string {
	group, _, found := strings.Cut(apiVersion, "/")
	if !found {
		return ""
	}
	return group
}
