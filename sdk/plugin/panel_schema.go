package plugin

import (
	"bytes"
	"encoding/json"
	"sort"
)

type PanelConfigProperty struct {
	Type       string                         `json:"type"`
	Items      *PanelConfigProperty           `json:"items,omitempty"`
	Properties map[string]PanelConfigProperty `json:"properties,omitempty"`
	Enum       []string                       `json:"enum,omitempty"`
	Required   []string                       `json:"required,omitempty"`
}

type PanelConfigSchema struct {
	Type       string                         `json:"type"`
	Properties map[string]PanelConfigProperty `json:"properties"`
	Required   []string                       `json:"required,omitempty"`
}

type PanelConfigSchemaMap map[PanelType]PanelConfigSchema

func (schemas PanelConfigSchemaMap) MarshalJSON() ([]byte, error) {
	keys := make([]string, 0, len(schemas))
	for key := range schemas {
		keys = append(keys, string(key))
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		writeJSONString(&buf, key)
		buf.WriteByte(':')
		raw, err := json.Marshal(schemas[PanelType(key)])
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (schema PanelConfigSchema) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`{"type":`)
	writeJSONString(&buf, schema.Type)
	buf.WriteString(`,"properties":`)
	raw, err := marshalPanelConfigProperties(schema.Properties)
	if err != nil {
		return nil, err
	}
	buf.Write(raw)
	if len(schema.Required) > 0 {
		buf.WriteString(`,"required":`)
		raw, err := json.Marshal(schema.Required)
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (prop PanelConfigProperty) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`{"type":`)
	writeJSONString(&buf, prop.Type)
	if prop.Items != nil {
		buf.WriteString(`,"items":`)
		raw, err := json.Marshal(prop.Items)
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	if prop.Properties != nil {
		buf.WriteString(`,"properties":`)
		raw, err := marshalPanelConfigProperties(prop.Properties)
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	if len(prop.Enum) > 0 {
		buf.WriteString(`,"enum":`)
		raw, err := json.Marshal(prop.Enum)
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	if len(prop.Required) > 0 {
		buf.WriteString(`,"required":`)
		raw, err := json.Marshal(prop.Required)
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func marshalPanelConfigProperties(properties map[string]PanelConfigProperty) ([]byte, error) {
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		writeJSONString(&buf, key)
		buf.WriteByte(':')
		raw, err := json.Marshal(properties[key])
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func writeJSONString(buf *bytes.Buffer, value string) {
	raw, _ := json.Marshal(value)
	buf.Write(raw)
}

func PanelConfigSchemas() PanelConfigSchemaMap {
	return PanelConfigSchemaMap{
		PanelTable: {
			Type: "object",
			Properties: props(
				prop("columns", array(columnObject())),
				prop("columnsSource", dataSource()),
				prop("watch", dataSource()),
				prop("refreshIntervalMs", number()),
				prop("controls", array(tableControl())),
				prop("tree", tableTree()),
				prop("defaultSort", sortKey()),
				prop("actionIds", array(stringProp())),
				prop("rowActionIds", array(stringProp())),
				prop("menuActionIds", array(stringProp())),
				prop("inlineActionIds", array(stringProp())),
				prop("selectable", boolProp()),
				prop("editable", boolProp()),
				prop("rowKey", array(stringProp())),
				prop("insert", dataSource()),
				prop("update", dataSource()),
				prop("delete", dataSource()),
				prop("emptyText", stringProp()),
				prop("note", stringProp()),
				prop("stagedEdits", boolProp()),
				prop("sqlCopy", PanelConfigProperty{Type: "object", Properties: props(prop("quote", enum("double", "backtick")), prop("table", array(stringProp())))}),
				prop("hiddenColumns", array(stringProp())),
				prop("exportable", boolProp()),
				prop("rowClick", enum("navigate", "detail", "select", "none")),
				prop("compact", boolProp()),
			),
		},
		PanelFileBrowser: {
			Type: "object",
			Properties: props(
				prop("pathParam", stringProp()),
				prop("routes", fileBrowserRoutes()),
				prop("upload", fileUpload()),
				prop("writable", boolProp()),
				prop("controls", array(streamControl())),
			),
		},
		PanelLogStream: {
			Type: "object",
			Properties: props(
				prop("controls", array(streamControl())),
				prop("allowPrevious", boolProp()),
				prop("since", boolProp()),
				prop("tail", boolProp()),
			),
		},
		PanelDocument: {
			Type: "object",
			Properties: props(
				prop("contentField", stringProp()),
				prop("language", stringProp()),
			),
		},
		PanelEnroll: {Type: "object", Properties: props()},
		PanelForm: {
			Type: "object",
			Properties: props(
				prop("submitRouteId", stringProp()),
				prop("submitMethod", enum("POST", "PUT", "PATCH", "DELETE")),
				prop("submitLabel", stringProp()),
				prop("params", stringMap()),
				prop("saveToast", saveToast()),
				prop("saveDismiss", enum("close")),
			),
		},
		PanelDashboard: {
			Type:       "object",
			Properties: props(prop("cells", array(panelObject()))),
		},
		PanelMetrics: {
			Type: "object",
			Properties: props(
				prop("stats", array(metricItem(false, false))),
				prop("gauges", array(metricItem(true, true))),
				prop("usage", array(objectDetailField())),
				prop("series", array(metricSeriesItem())),
			),
		},
		PanelGraph: {
			Type: "object",
			Properties: props(
				prop("layout", enum("grid", "lr", "tb", "manual")),
				prop("fitView", boolProp()),
				prop("expandRouteId", stringProp()),
				prop("expandParam", stringProp()),
				prop("exportable", boolProp()),
			),
		},
		PanelTrace: {Type: "object", Properties: props(prop("serviceField", stringProp()))},
		PanelKV: {
			Type: "object",
			Properties: props(
				prop("createRouteId", stringProp()),
				prop("readRouteId", stringProp()),
				prop("writeRouteId", stringProp()),
				prop("deleteRouteId", stringProp()),
				prop("keyParam", stringProp()),
				prop("writable", boolProp()),
				prop("valueTypes", array(stringProp())),
				prop("delimiter", stringProp()),
				prop("membersRouteId", stringProp()),
				prop("memberWriteRouteId", stringProp()),
				prop("memberDeleteRouteId", stringProp()),
				prop("expireRouteId", stringProp()),
				prop("renameRouteId", stringProp()),
				prop("copyRouteId", stringProp()),
				prop("originalKey", stringProp()),
			),
		},
		PanelTerminal: {
			Type: "object",
			Properties: props(
				prop("zoom", boolProp()),
				prop("search", boolProp()),
				prop("controls", array(streamControl())),
				prop("maxPanes", number()),
				prop("confirm", boolProp()),
				prop("shell", enum("posix")),
				prop("snippets", PanelConfigProperty{
					Type:       "object",
					Properties: props(prop("listRouteId", stringProp()), prop("runRouteId", stringProp())),
					Required:   []string{"listRouteId"},
				}),
			),
		},
		PanelCodeEditor: {
			Type: "object",
			Properties: props(
				prop("language", stringProp()),
				prop("initialContent", stringProp()),
				prop("saveRouteId", stringProp()),
				prop("saveMethod", enum("POST", "PUT", "PATCH", "DELETE")),
				prop("saveParams", stringMap()),
				prop("saveBodyKey", stringProp()),
				prop("saveExtra", object()),
				prop("watch", dataSource()),
				prop("refreshField", stringProp()),
				prop("dryRunKey", stringProp()),
				prop("originalKey", stringProp()),
				prop("saveToast", saveToast()),
				prop("saveDismiss", enum("close")),
			),
		},
		PanelDiff: {
			Type: "object",
			Properties: props(
				prop("language", stringProp()),
				prop("originalField", stringProp()),
				prop("modifiedField", stringProp()),
				prop("originalLabel", stringProp()),
				prop("modifiedLabel", stringProp()),
				prop("mode", enum("side_by_side", "unified")),
				prop("collapseUnchanged", boolProp()),
			),
		},
		PanelQueryEditor: {
			Type: "object",
			Properties: props(
				prop("language", stringProp()),
				prop("label", stringProp()),
				prop("executeLabel", stringProp()),
				prop("cancelLabel", stringProp()),
				prop("runningLabel", stringProp()),
				prop("emptyText", stringProp()),
				prop("initialQuery", stringProp()),
				prop("cancelRouteId", stringProp()),
				prop("cancelParams", stringMap()),
				prop("completionRouteId", stringProp()),
				prop("completionParams", stringMap()),
				prop("exportable", boolProp()),
				prop("controls", array(streamControl())),
				prop("runAtCursor", boolProp()),
				prop("explain", boolProp()),
			),
		},
		PanelHTTPClient: {
			Type: "object",
			Properties: props(
				prop("executeRouteId", stringProp()),
				prop("methods", array(stringProp())),
				prop("defaultMethod", stringProp()),
				prop("defaultUrl", stringProp()),
				prop("defaultHeaders", array(headerDefault())),
				prop("defaultBody", stringProp()),
			),
		},
		PanelRemoteDesktop: {
			Type: "object",
			Properties: props(
				prop("resize", boolProp()),
				prop("clipboard", boolProp()),
				prop("repeaterID", stringProp()),
				prop("viewOnlyField", stringProp()),
			),
		},
		PanelObjectDetail: {
			Type: "object",
			Properties: props(
				prop("sections", array(objectDetailSection())),
				prop("rawToggle", boolProp()),
				prop("watch", dataSource()),
			),
		},
		PanelTimeline: {
			Type: "object",
			Properties: props(
				prop("timestampField", stringProp()),
				prop("titleField", stringProp()),
				prop("bodyField", stringProp()),
				prop("severityField", stringProp()),
				prop("iconField", stringProp()),
				prop("resourceField", stringProp()),
				prop("emptyText", stringProp()),
				prop("refreshIntervalMs", number()),
				prop("watch", dataSource()),
			),
		},
		PanelTaskProgress: {
			Type: "object",
			Properties: props(
				prop("title", stringProp()),
				prop("cancelRouteId", stringProp()),
				prop("retryRouteId", stringProp()),
			),
		},
		PanelSplit: {
			Type: "object",
			Properties: props(
				prop("orientation", enum("horizontal", "vertical")),
				prop("panels", array(splitPanelObject())),
			),
		},
		PanelCanvas: {
			Type: "object",
			Properties: props(
				prop("width", number()),
				prop("height", number()),
				prop("scaleMode", enum("resize", "fit", "scroll")),
				prop("minScale", number()),
				prop("maxScale", number()),
				prop("hidpi", boolProp()),
				prop("interactive", boolProp()),
				prop("keyboard", boolProp()),
				prop("pointer", boolProp()),
				prop("wheelMode", enum("auto", "capture", "modified", "none")),
				prop("resizeEvents", boolProp()),
				prop("background", stringProp()),
				prop("focusOnPointer", boolProp()),
				prop("ariaLabel", stringProp()),
				prop("instructions", stringProp()),
			),
		},
		PanelWasm: {
			Type: "object",
			Properties: props(
				prop("entry", stringProp()),
				prop("runtime", enum("go", "generic")),
				prop("boot", wasmBoot()),
				prop("assets", array(wasmAsset())),
				prop("width", number()),
				prop("height", number()),
				prop("scaleMode", enum("fit", "resize", "scroll")),
				prop("capabilities", wasmCapabilities()),
				prop("bridge", wasmBridge()),
				prop("ariaLabel", stringProp()),
				prop("instructions", stringProp()),
			),
			Required: []string{"entry"},
		},
		PanelWebProxy: {
			Type: "object",
			Properties: props(
				prop("path", stringProp()),
				prop("capabilities", array(enum("clipboard", "downloads", "fullscreen", "popups"))),
				prop("openExternal", boolProp()),
				prop("inlineToolbar", boolProp()),
				prop("ariaLabel", stringProp()),
				prop("instructions", stringProp()),
			),
		},
	}
}

type schemaProp struct {
	key string
	val PanelConfigProperty
}

func prop(key string, val PanelConfigProperty) schemaProp {
	return schemaProp{key: key, val: val}
}

func props(items ...schemaProp) map[string]PanelConfigProperty {
	out := make(map[string]PanelConfigProperty, len(items))
	for _, item := range items {
		out[item.key] = item.val
	}
	return out
}

func stringProp() PanelConfigProperty { return PanelConfigProperty{Type: "string"} }
func boolProp() PanelConfigProperty   { return PanelConfigProperty{Type: "boolean"} }
func number() PanelConfigProperty     { return PanelConfigProperty{Type: "number"} }
func object() PanelConfigProperty     { return PanelConfigProperty{Type: "object"} }

func fileBrowserRoutes() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("read", stringProp()),
			prop("download", stringProp()),
			prop("write", stringProp()),
			prop("mkdir", stringProp()),
			prop("rename", stringProp()),
			prop("delete", stringProp()),
			prop("move", stringProp()),
			prop("copy", stringProp()),
			prop("chmod", stringProp()),
			prop("chown", stringProp()),
			prop("archive", stringProp()),
			prop("search", stringProp()),
			prop("details", stringProp()),
			prop("link", stringProp()),
		),
	}
}

func fileUpload() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("routeId", stringProp()),
			prop("fieldName", stringProp()),
			prop("multiple", boolProp()),
			prop("maxBytes", number()),
			prop("keepBoth", enum(string(KeepBothExclusive), string(KeepBothChecked))),
		),
	}
}

func conditionObject() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("allOf", array(ruleObject())),
			prop("anyOf", array(ruleObject())),
		),
	}
}

func ruleObject() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("field", stringProp()),
			prop("op", enum("eq", "neq", "in", "nin", "empty", "notEmpty")),
			prop("value", object()),
		),
		Required: []string{"field", "op"},
	}
}

func array(item PanelConfigProperty) PanelConfigProperty {
	return PanelConfigProperty{Type: "array", Items: &item}
}

func enum(values ...string) PanelConfigProperty {
	return PanelConfigProperty{Type: "string", Enum: values}
}

func stringMap() PanelConfigProperty {
	return PanelConfigProperty{Type: "object", Properties: map[string]PanelConfigProperty{"*": stringProp()}}
}

func dataSource() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("routeId", stringProp()),
			prop("method", enum("GET", "POST", "PUT", "PATCH", "DELETE", "WS")),
			prop("params", stringMap()),
			prop("synced", boolProp()),
		),
		Required: []string{"routeId"},
	}
}

func streamControl() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("param", stringProp()),
			prop("label", stringProp()),
			prop("options", array(PanelConfigProperty{Type: "object", Properties: props(prop("label", stringProp()), prop("value", stringProp())), Required: []string{"label", "value"}})),
			prop("optionsSource", dataSource()),
		),
		Required: []string{"param"},
	}
}

func tableTree() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("idKey", stringProp()),
			prop("hasChildrenKey", stringProp()),
			prop("parentParam", stringProp()),
			prop("whenParam", stringProp()),
		),
		Required: []string{"idKey"},
	}
}

func tableControl() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("param", stringProp()),
			prop("label", stringProp()),
			prop("type", enum(string(TableControlToggle), string(TableControlSelect))),
			prop("on", stringProp()),
			prop("default", stringProp()),
			prop("options", array(PanelConfigProperty{Type: "object", Properties: props(prop("value", stringProp()), prop("label", stringProp())), Required: []string{"value"}})),
		),
		Required: []string{"param", "label"},
	}
}

func saveToast() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("summary", stringProp()),
			prop("detail", stringProp()),
			prop("severity", enum("info", "success", "warn", "danger", "secondary")),
		),
	}
}

func optionObject() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("label", stringProp()),
			prop("value", object()),
		),
		Required: []string{"label", "value"},
	}
}

func severityMap() PanelConfigProperty {
	return PanelConfigProperty{Type: "object", Properties: map[string]PanelConfigProperty{"*": enum("info", "success", "warn", "danger", "secondary")}}
}

func columnObject() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("key", stringProp()),
			prop("label", stringProp()),
			prop("sortable", boolProp()),
			prop("type", enum("text", "badge", "bytes", "datetime", "relative_time", "duration", "number", "percent", "bool", "json", "icon", "list")),
			prop("width", stringProp()),
			prop("editable", boolProp()),
			prop("editor", enum("text", "textarea", "number", "toggle", "select", "json")),
			prop("options", array(optionObject())),
			prop("readOnly", boolProp()),
			prop("nullable", boolProp()),
			prop("precision", number()),
			prop("severities", severityMap()),
			prop("filterable", boolProp()),
			prop("filterOps", array(enum("eq", "ne", "contains", "notcontains", "starts", "ends", "gt", "gte", "lt", "lte", "null", "notnull"))),
			prop("dataType", stringProp()),
			prop("primaryKey", boolProp()),
			prop("foreignKey", stringProp()),
			prop("redacted", boolProp()),
			prop("reveal", stringProp()),
			prop("revealParams", stringMap()),
			prop("minWidth", stringProp()),
			prop("maxWidth", stringProp()),
			prop("priority", enum("high", "low")),
			prop("truncate", enum("end", "middle")),
			prop("textKey", stringProp()),
			prop("boolLabels", array(stringProp())),
		),
		Required: []string{"key", "label"},
	}
}

func wasmBoot() PanelConfigProperty {
	return PanelConfigProperty{Type: "object", Properties: props(prop("scripts", array(stringProp())))}
}

func wasmAsset() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("path", stringProp()),
			prop("mime", stringProp()),
			prop("source", dataSource()),
		),
		Required: []string{"path", "source"},
	}
}

func wasmCapabilities() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("audio", boolProp()),
			prop("fullscreen", boolProp()),
			prop("pointerLock", boolProp()),
			prop("gamepad", boolProp()),
		),
	}
}

func wasmBridge() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("routes", array(wasmBridgeRoute())),
			prop("streams", array(wasmBridgeStream())),
		),
	}
}

func wasmBridgeRoute() PanelConfigProperty {
	return PanelConfigProperty{
		Type:       "object",
		Properties: props(prop("routeId", stringProp()), prop("method", enum("GET", "POST", "PUT", "PATCH", "DELETE")), prop("params", stringMap())),
		Required:   []string{"routeId"},
	}
}

func wasmBridgeStream() PanelConfigProperty {
	return PanelConfigProperty{
		Type:       "object",
		Properties: props(prop("routeId", stringProp()), prop("params", stringMap())),
		Required:   []string{"routeId"},
	}
}

func sortKey() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("field", stringProp()),
			prop("desc", boolProp()),
		),
		Required: []string{"field"},
	}
}

func headerDefault() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("key", stringProp()),
			prop("value", stringProp()),
		),
		Required: []string{"key", "value"},
	}
}

func metricItem(withMax, withThresholds bool) PanelConfigProperty {
	properties := props(
		prop("key", stringProp()),
		prop("label", stringProp()),
		prop("unit", stringProp()),
	)
	if withMax {
		properties["max"] = number()
	}
	if withThresholds {
		properties["warnAt"] = number()
		properties["criticalAt"] = number()
		properties["lowerIsWorse"] = boolProp()
	}
	return PanelConfigProperty{Type: "object", Properties: properties, Required: []string{"key"}}
}

func metricSeriesItem() PanelConfigProperty {
	item := metricItem(false, true)
	item.Properties["group"] = stringProp()
	item.Properties["thresholdOf"] = stringProp()
	return item
}

func objectDetailSection() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("title", stringProp()),
			prop("layout", enum(string(SectionList), string(SectionStats), string(SectionFacts))),
			prop("fields", array(objectDetailField())),
		),
	}
}

func objectDetailField() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("key", stringProp()),
			prop("label", stringProp()),
			prop("type", stringProp()),
			prop("usage", objectDetailUsage()),
			prop("copy", boolProp()),
			prop("unit", stringProp()),
			prop("precision", number()),
			prop("emptyText", stringProp()),
			prop("redacted", boolProp()),
			prop("reveal", stringProp()),
			prop("severities", stringMap()),
		),
		Required: []string{"key"},
	}
}

func objectDetailUsage() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("percentKey", stringProp()),
			prop("usedKey", stringProp()),
			prop("totalKey", stringProp()),
			prop("usedType", stringProp()),
			prop("totalType", stringProp()),
			prop("unit", stringProp()),
			prop("totalLabel", stringProp()),
			prop("warnAt", number()),
			prop("criticalAt", number()),
			prop("lowerIsWorse", boolProp()),
		),
	}
}

func panelObject() PanelConfigProperty {
	return PanelConfigProperty{
		Type: "object",
		Properties: props(
			prop("key", stringProp()),
			prop("label", stringProp()),
			prop("icon", object()),
			prop("panel", stringProp()),
			prop("source", dataSource()),
			prop("config", object()),
			prop("variants", array(object())),
			prop("span", number()),
			prop("visibleWhen", conditionObject()),
		),
		Required: []string{"key", "panel"},
	}
}

func splitPanelObject() PanelConfigProperty {
	schema := panelObject()
	schema.Properties["size"] = number()
	schema.Properties["minSize"] = number()
	return schema
}
