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
