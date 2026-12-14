package sqldb

import (
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Caps on what a completion catalog carries, so a schema with hundreds of
// thousands of objects still answers in one small response. Past the column
// cap the catalog keeps whole tables only and serves the rest's columns one
// table at a time; past another cap it is marked truncated.
const (
	CatalogColumnCap   = 50000
	CatalogTableCap    = 20000
	CatalogFunctionCap = 10000
)

// maxOverloads keeps signature help readable for heavily overloaded names.
const maxOverloads = 6

// Catalog builds a SQL completion catalog: namespaces, tables with their
// columns, and functions with their overloads grouped under one entry.
type Catalog struct {
	out        plugin.CompletionCatalog
	seen       map[string]bool
	functions  map[string]int
	columns    int
	tables     int
	namespaces map[string]bool
	lastParent string
	lastStart  int
}

func NewCatalog(defaultNamespace string) *Catalog {
	return &Catalog{
		out:        plugin.CompletionCatalog{Items: []plugin.CompletionItem{}, DefaultNamespace: defaultNamespace},
		seen:       map[string]bool{},
		functions:  map[string]int{},
		namespaces: map[string]bool{},
	}
}

func (c *Catalog) add(item plugin.CompletionItem) {
	key := itemKey(item)
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	c.out.Items = append(c.out.Items, item)
}

func itemKey(item plugin.CompletionItem) string {
	return string(item.Kind) + "\x00" + item.Parent + "\x00" + item.Label
}

// Keywords adds multi-word keywords the dialect's own list lacks.
func (c *Catalog) Keywords(words ...string) {
	for _, w := range words {
		c.add(plugin.CompletionItem{Label: w, Kind: plugin.CompletionKeyword})
	}
}

func (c *Catalog) Namespace(name, detail string) {
	if c.namespaces[name] {
		return
	}
	c.namespaces[name] = true
	c.add(plugin.CompletionItem{Label: name, Kind: plugin.CompletionNamespace, Detail: detail})
}

// Table adds a table or view; view selects the kind, comment becomes its info.
func (c *Catalog) Table(namespace, name string, view bool, comment string) {
	if c.tables >= CatalogTableCap {
		c.out.Truncated = true
		return
	}
	c.tables++
	kind, detail := plugin.CompletionTable, "table"
	if view {
		kind, detail = plugin.CompletionView, "view"
	}
	c.add(plugin.CompletionItem{Label: name, Kind: kind, Detail: detail, Parent: namespace, Info: comment})
}

// Column adds a column of namespace.table with its type. Columns arrive
// grouped by table; past the cap the table being cut loses the columns it
// already has, so every table is either whole or left to be asked for.
func (c *Catalog) Column(namespace, table, name, typ string, notes ...string) {
	parent := namespace + "." + table
	if c.out.ColumnsOnDemand {
		return
	}
	if c.columns >= CatalogColumnCap {
		c.out.ColumnsOnDemand = true
		if parent == c.lastParent {
			c.dropFrom(c.lastStart)
		}
		return
	}
	if parent != c.lastParent {
		c.lastParent, c.lastStart = parent, len(c.out.Items)
	}
	c.columns++
	info := strings.Join(append([]string{typ}, nonEmpty(notes)...), " · ")
	c.add(plugin.CompletionItem{Label: name, Kind: plugin.CompletionColumn, Detail: typ, Info: info, Parent: parent})
}

func (c *Catalog) dropFrom(start int) {
	for _, item := range c.out.Items[start:] {
		delete(c.seen, itemKey(item))
	}
	c.out.Items = c.out.Items[:start]
}

// SplitRelation splits a column parent ("public.orders") into its namespace
// and table at the first dot.
func SplitRelation(parent string) (namespace, table string, ok bool) {
	namespace, table, ok = strings.Cut(parent, ".")
	return namespace, table, ok && namespace != "" && table != ""
}

// Function adds one overload; overloads of a name share an entry.
func (c *Catalog) Function(name string, params []string, returns, info string) {
	sig := plugin.CompletionSignature{Params: params, Returns: returns}
	if at, ok := c.functions[name]; ok {
		item := &c.out.Items[at]
		if len(item.Signatures) < maxOverloads {
			item.Signatures = append(item.Signatures, sig)
		}
		return
	}
	if len(c.functions) >= CatalogFunctionCap {
		c.out.Truncated = true
		return
	}
	c.functions[name] = len(c.out.Items)
	c.out.Items = append(c.out.Items, plugin.CompletionItem{
		Label: name, Kind: plugin.CompletionFunction, Detail: returns, Info: info,
		Signatures: []plugin.CompletionSignature{sig},
	})
}

func (c *Catalog) Result() plugin.CompletionCatalog { return c.out }

// SplitParams splits a function argument list ("a integer, b text DEFAULT
// 'x,y'") at its top-level commas.
func SplitParams(list string) []string {
	list = strings.TrimSpace(list)
	if list == "" {
		return []string{}
	}
	var out []string
	depth, start := 0, 0
	var quote rune
	for i, r := range list {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			depth--
		case r == ',' && depth == 0:
			out = append(out, strings.TrimSpace(list[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(list[start:]))
}

func nonEmpty(values []string) []string {
	out := values[:0:0]
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}
