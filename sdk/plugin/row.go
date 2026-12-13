package plugin

import "strings"

// A table row is a map of its data fields plus envelope keys the framework
// reads: the resource the row opens, the key that addresses it for edits, and
// the links its cells navigate to. Every envelope key starts with NUL, which
// no SQL identifier, document field name or other data key can contain, so a
// user column named "ref", "key" or anything else never collides with the
// envelope and always renders as data.
const (
	// RowRef holds the row's ResourceIdentity when the row opens a resource
	// detail view or feeds ${resource.*} action params.
	RowRef = "\x00ref"
	// RowKey holds the values that address the row for update and delete.
	RowKey = "\x00key"
	// RowLinks maps a column to the ResourceIdentity its cell navigates to.
	RowLinks = "\x00links"
)

const rowMetaPrefix = "\x00"

// IsRowMeta reports whether key is a framework envelope key, not row data.
func IsRowMeta(key string) bool {
	return strings.HasPrefix(key, rowMetaPrefix)
}

// RefOf returns the row's resource identity, if it has one.
func RefOf[R ~map[string]any](row R) (ResourceIdentity, bool) {
	ref, ok := row[RowRef].(ResourceIdentity)
	return ref, ok
}

// RecordField is a ${record.*} template path for an envelope key, e.g.
// RecordField(RowKey) for an action body that sends the row's key.
func RecordField(key string) string {
	return "${record." + key + "}"
}
