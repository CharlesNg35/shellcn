package plugin

// CompletionKind classifies a completion entry; the editor picks its icon,
// its ranking and where it is offered (columns after `table.`, methods after
// a dot) from it.
type CompletionKind string

const (
	CompletionKeyword   CompletionKind = "keyword"
	CompletionNamespace CompletionKind = "namespace"
	CompletionTable     CompletionKind = "table"
	CompletionView      CompletionKind = "view"
	CompletionColumn    CompletionKind = "column"
	CompletionFunction  CompletionKind = "function"
	CompletionMethod    CompletionKind = "method"
	CompletionCommand   CompletionKind = "command"
	CompletionSnippet   CompletionKind = "snippet"
)

// CompletionSignature is one overload of a function or command, shown as
// signature help while its arguments are typed.
type CompletionSignature struct {
	Params  []string `json:"params"`
	Returns string   `json:"returns,omitempty"`
}

// CompletionItem is one entry of a query editor's completion catalog.
// Parent places it in the object tree: the namespace of a table ("public"),
// the table of a column ("public.orders"); top-level entries leave it empty.
type CompletionItem struct {
	Label      string                `json:"label"`
	Kind       CompletionKind        `json:"type,omitempty"`
	Detail     string                `json:"detail,omitempty"`
	Info       string                `json:"info,omitempty"`
	Apply      string                `json:"apply,omitempty"`
	Parent     string                `json:"parent,omitempty"`
	Signatures []CompletionSignature `json:"signatures,omitempty"`
}

// CompletionCatalog answers a query editor's completion route.
// DefaultNamespace is where unqualified names resolve (the search path's
// first schema, the selected database), so its tables complete unqualified.
// Truncated reports a catalog cut at the plugin's size cap.
// ColumnsOnDemand reports that tables listed without columns have them left
// out, not missing: the editor asks the same route for one table's columns
// with the CompletionRelationParam param set to the table's column parent
// ("public.orders") when a completion needs them.
type CompletionCatalog struct {
	Items            []CompletionItem `json:"items"`
	DefaultNamespace string           `json:"defaultNamespace,omitempty"`
	Truncated        bool             `json:"truncated,omitempty"`
	ColumnsOnDemand  bool             `json:"columnsOnDemand,omitempty"`
}

// CompletionRelationParam names the param of a completion route's request
// for one table's columns.
const CompletionRelationParam = "relation"
