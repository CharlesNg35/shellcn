package extplugin

import (
	"context"
	"debug/buildinfo"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	goplugin "github.com/hashicorp/go-plugin"

	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const sdkModule = "github.com/charlesng35/shellcn/sdk"

// legacyProtocols are older wire versions the host still negotiates, only to
// learn the plugin's name and refuse it with an actionable message.
var legacyProtocols = []int{1}

// IncompatibleError refuses a plugin binary built for another plugin protocol.
// SDK describes the SDK the binary was built with, as sdkOf reads it.
type IncompatibleError struct {
	Plugin   string
	Binary   string
	SDK      string
	Protocol int
}

func (e *IncompatibleError) Error() string {
	name := e.Binary
	if e.Plugin != "" {
		name = fmt.Sprintf("%q (%s)", e.Plugin, e.Binary)
	}
	sdk := e.SDK
	if sdk == "" {
		sdk = "an unknown ShellCN SDK"
	}
	advice := "Rebuild it against the current SDK or install a release made for this gateway."
	if e.Protocol > grpcplugin.ProtocolVersion {
		advice = "Upgrade the gateway, or install a plugin release made for this gateway."
	}
	return fmt.Sprintf("plugin %s was built with %s, which speaks plugin protocol %d; this gateway requires plugin protocol %d (SDK %s or later). %s",
		name, sdk, e.Protocol, grpcplugin.ProtocolVersion, grpcplugin.ProtocolSDKVersion, advice)
}

func (e *IncompatibleError) Unwrap() error { return plugin.ErrNotSupported }

// handshakePlugins offers the current protocol plus the legacy ones, so an
// old plugin completes the handshake and can be named before it is refused.
func handshakePlugins() map[int]goplugin.PluginSet {
	sets := map[int]goplugin.PluginSet{grpcplugin.ProtocolVersion: grpcplugin.Plugins(nil)}
	for _, v := range legacyProtocols {
		sets[v] = grpcplugin.Plugins(nil)
	}
	return sets
}

// refuseLegacy names a plugin that negotiated a legacy protocol and returns
// the error refusing it. The manifest RPC is unchanged across versions, so the
// name is read from it on a best-effort basis.
func refuseLegacy(path string, protocol int, dispensed *grpcplugin.Client) error {
	err := &IncompatibleError{Binary: filepath.Base(path), SDK: sdkOf(path), Protocol: protocol}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if info, ierr := fetchInfo(ctx, &clientRef{client: dispensed.Plugin}); ierr == nil {
		err.Plugin = info.manifest.Name
	}
	return err
}

var newerProtocol = regexp.MustCompile(`(?i)incompatible API version with plugin\. Plugin version: (\d+)`)

// incompatibleSpawn turns go-plugin's handshake refusal of a plugin newer than
// this gateway into an IncompatibleError; other errors pass through.
func incompatibleSpawn(path string, err error) error {
	m := newerProtocol.FindStringSubmatch(err.Error())
	if m == nil {
		return err
	}
	protocol, _ := strconv.Atoi(m[1])
	return &IncompatibleError{Binary: filepath.Base(path), SDK: sdkOf(path), Protocol: protocol}
}

// sdkOf describes the SDK a plugin binary was built with, from its Go build
// info, without running it.
func sdkOf(path string) string {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path != sdkModule {
			continue
		}
		switch {
		case dep.Replace == nil:
			return "ShellCN SDK " + dep.Version
		case dep.Replace.Version != "" && dep.Replace.Version != "(devel)":
			return "ShellCN SDK " + dep.Replace.Version
		default:
			return "a locally replaced ShellCN SDK"
		}
	}
	return ""
}
