package pluginregistry

import "github.com/charlesng35/shellcn/sdk/plugin"

// Capability names an optional plugin interface.
type Capability int

const (
	CapConfigChecker Capability = iota
	CapConfigProber
)

// CapabilityDeclarer is implemented by a plugin whose type carries every
// optional method but serves only the ones it declares, such as a plugin
// forwarded to a subprocess.
type CapabilityDeclarer interface {
	DeclaresCapability(Capability) bool
}

// ConfigCheckerOf returns p's ConfigChecker when p implements and declares it.
func ConfigCheckerOf(p plugin.Plugin) (plugin.ConfigChecker, bool) {
	c, ok := p.(plugin.ConfigChecker)
	if !ok || !declares(p, CapConfigChecker) {
		return nil, false
	}
	return c, true
}

// ConfigProberOf returns p's ConfigProber when p implements and declares it.
func ConfigProberOf(p plugin.Plugin) (plugin.ConfigProber, bool) {
	c, ok := p.(plugin.ConfigProber)
	if !ok || !declares(p, CapConfigProber) {
		return nil, false
	}
	return c, true
}

func declares(p plugin.Plugin, c Capability) bool {
	d, ok := p.(CapabilityDeclarer)
	return !ok || d.DeclaresCapability(c)
}
