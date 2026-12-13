package plugin_test

import (
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func withUsage(usage plugin.UsageSpec) (plugin.Manifest, []plugin.Route) {
	m, routes := sampleManifest()
	for i := range m.Tabs {
		cfg, ok := m.Tabs[i].Config.(plugin.ObjectDetailConfig)
		if !ok || len(cfg.Sections) == 0 {
			continue
		}
		cfg.Sections[0].Fields[0].Usage = &usage
		m.Tabs[i].Config = cfg
		return m, routes
	}
	for ri := range m.Resources {
		for vi := range m.Resources[ri].Detail.Tabs {
			p := &m.Resources[ri].Detail.Tabs[vi]
			if cfg, ok := p.Config.(plugin.ObjectDetailConfig); ok && len(cfg.Sections) > 0 {
				cfg.Sections[0].Fields[0].Usage = &usage
				p.Config = cfg
				return m, routes
			}
		}
	}
	panic("sample manifest has no usage field")
}

func TestThresholdsFollowTheirDirection(t *testing.T) {
	ok := []plugin.UsageSpec{
		{PercentKey: "p", WarnAt: 80, CriticalAt: 95},
		{PercentKey: "p", WarnAt: 20, CriticalAt: 5, LowerIsWorse: true},
		{PercentKey: "p", WarnAt: 20, LowerIsWorse: true},
	}
	for _, u := range ok {
		m, routes := withUsage(u)
		if err := plugin.Validate(m, routes); err != nil {
			t.Errorf("%+v: %v", u, err)
		}
	}
	bad := map[string]plugin.UsageSpec{
		"is below warnAt": {PercentKey: "p", WarnAt: 20, CriticalAt: 5},
		"is above warnAt": {PercentKey: "p", WarnAt: 80, CriticalAt: 95, LowerIsWorse: true},
	}
	for want, u := range bad {
		m, routes := withUsage(u)
		if err := plugin.Validate(m, routes); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", u, err, want)
		}
	}
}
