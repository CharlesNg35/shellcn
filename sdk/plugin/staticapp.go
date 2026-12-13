package plugin

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

// StaticApp is a complete plugin for an app that runs entirely in the user's
// browser as a wasm panel: the gateway only serves its files and holds no
// connection. Files holds the assets at their asset paths; Entry (default
// "app.js") and Boot scripts must be among Assets; Validate checks that and
// that every asset is in Files. ModTime is the assets' modification time for
// HTTP caching (zero: when the process started).
type StaticApp struct {
	Name         string
	Version      string
	Title        string
	Description  string
	Icon         Icon
	Category     Category
	PanelLabel   string
	PanelIcon    Icon
	Entry        string
	Boot         []string
	Assets       []string
	Capabilities WasmCapabilities
	AriaLabel    string
	Instructions string
	Files        fs.FS
	ModTime      time.Time
}

var processStart = time.Now()

// Validate reports an Entry or Boot script missing from Assets, or an asset
// missing from Files.
func (a StaticApp) Validate() error {
	var problems []string
	for _, name := range append([]string{a.entry()}, a.Boot...) {
		if !slices.Contains(a.Assets, name) {
			problems = append(problems, fmt.Sprintf("%q is not in Assets", name))
		}
	}
	for _, name := range a.Assets {
		if _, err := fs.Stat(a.Files, name); err != nil {
			problems = append(problems, fmt.Sprintf("asset %q is not in Files", name))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: static app %s: %s", ErrInvalidInput, a.Name, strings.Join(problems, "; "))
	}
	return nil
}

func (a StaticApp) Manifest() Manifest {
	assets := make([]WasmAsset, 0, len(a.Assets))
	for _, name := range a.Assets {
		assets = append(assets, WasmAsset{
			Path:   name,
			MIME:   AssetMIME(name),
			Source: DataSource{RouteID: a.assetRoute(), Params: map[string]string{"path": name}},
		})
	}
	return Manifest{
		APIVersion:          CurrentAPIVersion,
		Name:                a.Name,
		Version:             a.Version,
		Title:               a.Title,
		Description:         a.Description,
		Icon:                a.Icon,
		Category:            a.Category,
		Layout:              LayoutSingle,
		SupportedTransports: []Transport{TransportDirect},
		Tabs: []Panel{{
			Key:   "app",
			Label: a.PanelLabel,
			Icon:  a.PanelIcon,
			Type:  PanelWasm,
			Config: WasmConfig{
				Entry:        a.entry(),
				Runtime:      WasmRuntimeGeneric,
				ScaleMode:    WasmScaleResize,
				Boot:         WasmBoot{Scripts: a.Boot},
				Assets:       assets,
				Capabilities: a.Capabilities,
				AriaLabel:    a.AriaLabel,
				Instructions: a.Instructions,
			},
		}},
	}
}

func (a StaticApp) Routes() []Route {
	return []Route{{
		ID: a.assetRoute(), Method: MethodGet, Path: "/asset",
		Permission: a.Name + ".read", Risk: RiskSafe, AuditEvent: a.assetRoute(),
		Handle: a.serveAsset,
	}}
}

func (StaticApp) Connect(context.Context, ConnectConfig) (Session, error) {
	return staticSession{}, nil
}

func (a StaticApp) entry() string {
	if a.Entry == "" {
		return "app.js"
	}
	return a.Entry
}

func (a StaticApp) modTime() time.Time {
	if a.ModTime.IsZero() {
		return processStart
	}
	return a.ModTime
}

func (a StaticApp) assetRoute() string { return a.Name + ".asset" }

func (a StaticApp) serveAsset(rc *RequestContext) (any, error) {
	name := path.Clean(strings.TrimPrefix(rc.ParamOrQuery("path"), "/"))
	if name == "." || strings.HasPrefix(name, "../") || name == ".." || !slices.Contains(a.Assets, name) {
		return nil, fmt.Errorf("%w: asset not found", ErrNotFound)
	}
	data, err := fs.ReadFile(a.Files, name)
	if err != nil {
		return nil, fmt.Errorf("%w: asset not found", ErrNotFound)
	}
	return &Download{
		Name:    name,
		MIME:    AssetMIME(name),
		Size:    int64(len(data)),
		Inline:  true,
		Body:    io.NopCloser(bytes.NewReader(data)),
		ModTime: a.modTime(),
	}, nil
}

// AssetMIME is the content type served for a browser app's asset file.
func AssetMIME(name string) string {
	switch path.Ext(name) {
	case ".js", ".mjs":
		return "text/javascript"
	case ".wasm":
		return "application/wasm"
	case ".css":
		return "text/css"
	case ".json":
		return "application/json"
	default:
		return "application/octet-stream"
	}
}

type staticSession struct{ NoChannels }

func (staticSession) HealthCheck(context.Context) error { return nil }
func (staticSession) Close() error                      { return nil }
