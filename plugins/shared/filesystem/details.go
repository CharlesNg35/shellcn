package filesystem

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Detailer is an optional Client capability: protocol facts about one path
// the common entry fields cannot carry (object storage class, DOS attributes,
// a TLS session), shown under the entry's properties.
type Detailer interface {
	Details(ctx context.Context, p string) ([]DetailSection, error)
}

type DetailSection struct {
	Title string      `json:"title"`
	Rows  []DetailRow `json:"rows"`
}

type DetailRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	// Mono renders the value in a fixed-width face (ids, hashes, SDDL).
	Mono bool `json:"mono,omitempty"`
	// Time marks an RFC 3339 value the browser shows in the user's own date
	// format.
	Time bool `json:"time,omitempty"`
}

// Rows collects label/value pairs and skips empty values, so a backend lists
// every fact it knows without a check per field.
type Rows []DetailRow

func (r *Rows) Add(label, value string) {
	if value = strings.TrimSpace(value); value != "" {
		*r = append(*r, DetailRow{Label: label, Value: value})
	}
}

func (r *Rows) Mono(label, value string) {
	if value = strings.TrimSpace(value); value != "" {
		*r = append(*r, DetailRow{Label: label, Value: value, Mono: true})
	}
}

func (r *Rows) Time(label string, t time.Time) {
	if !t.IsZero() {
		*r = append(*r, DetailRow{Label: label, Value: t.UTC().Format(time.RFC3339), Time: true})
	}
}

// Section returns the rows as a titled section, or nil when there are none.
func (r Rows) Section(title string) []DetailSection {
	if len(r) == 0 {
		return nil
	}
	return []DetailSection{{Title: title, Rows: r}}
}

type detailsResult struct {
	Sections []DetailSection `json:"sections"`
}

func WithDetails(prefix string) FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Routes.Details = prefix + ".files.details" }
}

// WithLink wires a route answering {url, expiresIn} for the path param and an
// "expiry" param in seconds.
func WithLink(routeID string) FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Routes.Link = routeID }
}

func (h handlers) details(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	d, ok := fs.(Detailer)
	if !ok {
		return nil, errUnsupported("details")
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	sections, err := d.Details(rc.Ctx, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	if sections == nil {
		sections = []DetailSection{}
	}
	return detailsResult{Sections: sections}, nil
}

// FormatAttributes names the set flags of a bit field in declaration order.
func FormatAttributes(bits uint32, names []AttributeName) string {
	var out []string
	for _, n := range names {
		if bits&n.Bit != 0 {
			out = append(out, n.Name)
		}
	}
	return strings.Join(out, ", ")
}

type AttributeName struct {
	Bit  uint32
	Name string
}

// IDName shows a numeric owner id with its name when the name is known.
func IDName(id int, name string) string {
	if name == "" || name == fmt.Sprint(id) {
		return fmt.Sprint(id)
	}
	return fmt.Sprintf("%s (%d)", name, id)
}
