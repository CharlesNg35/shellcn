package kubernetes

import "github.com/charlesng35/shellcn/sdk/plugin"

func configPrefix(secret bool) string {
	if secret {
		return "kubernetes.secret"
	}
	return "kubernetes.configmap"
}

// configDataTab is the key/value view of a ConfigMap or Secret. Secret rows
// carry no value; one is fetched only through the audited reveal route.
func configDataTab(secret bool) plugin.Panel {
	p := configPrefix(secret)
	cols := []plugin.Column{col("key", "Key"), col("size", "Size", func(c *plugin.Column) { c.Type = plugin.ColumnBytes })}
	empty, note := "This ConfigMap has no data.", ""
	if secret {
		empty = "This Secret has no data."
		note = "Values stay hidden. Revealing one is recorded in the audit log."
	} else {
		cols = append(cols, col("preview", "Value", notSort))
	}
	cols = append(cols, col("binary", "Binary", boolCol))
	return plugin.Panel{
		Key: "data", Label: "Data", Icon: plugin.Lucide("list"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: p + ".keys", Params: map[string]string{"namespace": "${resource.namespace}", "name": "${resource.name}"}},
		Config: plugin.TableConfig{
			Columns:      cols,
			ActionIDs:    []string{p + ".key.add"},
			RowActionIDs: []string{p + ".edit", p + ".key.remove"},
			EmptyText:    empty,
			Note:         note,
		},
	}
}

func configDataActions() []plugin.Action {
	var out []plugin.Action
	for _, secret := range []bool{false, true} {
		p := configPrefix(secret)
		keyParams := map[string]string{"namespace": "${record.namespace}", "name": "${record.name}", "key": "${record.key}"}
		edit := plugin.Action{
			ID: p + ".edit", Label: "Edit value", Icon: plugin.Lucide("pencil"),
			RouteID: p + ".value", Open: plugin.OpenDialog, Panel: plugin.PanelCodeEditor,
			Params: keyParams, Target: "${record.key}",
			Config: plugin.CodeEditorConfig{
				SaveRouteID: p + ".value.set", SaveMethod: plugin.MethodPut,
				RefreshField: "content", OriginalKey: "original",
				SaveToast: &plugin.SaveToast{Summary: "Value saved"},
			},
			EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "binary", Op: plugin.OpNeq, Value: true}}},
		}
		if secret {
			edit.RouteID = p + ".reveal"
			edit.Label = "Reveal value"
			edit.Icon = plugin.Lucide("eye")
			edit.Confirm = true
			edit.ConfirmText = "Show this Secret value in clear text? The reveal is recorded in the audit log."
			edit.Target = "${record.key} in ${record.name}"
			// The save is checked on the Secret's resourceVersion, never on the
			// loaded plaintext, and closes the editor so the next edit starts
			// from the refreshed row's version.
			cfg := edit.Config.(plugin.CodeEditorConfig)
			cfg.OriginalKey = ""
			cfg.SaveParams = map[string]string{
				"namespace": "${record.namespace}", "name": "${record.name}",
				"key": "${record.key}", "resourceVersion": "${record.resourceVersion}",
			}
			cfg.SaveDismiss = plugin.SaveDismissClose
			edit.Config = cfg
		}
		out = append(out,
			edit,
			plugin.Action{
				ID: p + ".key.add", Label: "Add key", Icon: plugin.Lucide("plus"), RouteID: p + ".key.add",
				Params: map[string]string{"namespace": "${resource.namespace}", "name": "${resource.name}"},
			},
			plugin.Action{
				ID: p + ".key.remove", Label: "Remove key", Icon: plugin.Lucide("trash"), RouteID: p + ".key.remove",
				Params: keyParams, Target: "${record.key}", Confirm: true,
				ConfirmText: "Remove this key? Pods that read it pick up the change or fail on their next start.",
				Bulk:        true,
				Noun:        &plugin.Noun{One: "key", Other: "keys"},
			},
		)
	}
	return out
}
