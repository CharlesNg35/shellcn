package plugin_test

import (
	"encoding/json"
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
		{PercentKey: "p", WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)},
		{PercentKey: "p", WarnAt: plugin.Threshold(20), CriticalAt: plugin.Threshold(5), LowerIsWorse: true},
		{PercentKey: "p", WarnAt: plugin.Threshold(20), LowerIsWorse: true},
	}
	for _, u := range ok {
		m, routes := withUsage(u)
		if err := plugin.Validate(m, routes); err != nil {
			t.Errorf("%+v: %v", u, err)
		}
	}
	bad := map[string]plugin.UsageSpec{
		"is below warnAt": {PercentKey: "p", WarnAt: plugin.Threshold(20), CriticalAt: plugin.Threshold(5)},
		"is above warnAt": {PercentKey: "p", WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95), LowerIsWorse: true},
	}
	for want, u := range bad {
		m, routes := withUsage(u)
		if err := plugin.Validate(m, routes); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", u, err, want)
		}
	}
}

func TestAZeroThresholdIsSetAndSent(t *testing.T) {
	m, routes := withUsage(plugin.UsageSpec{PercentKey: "p", WarnAt: plugin.Threshold(10), CriticalAt: plugin.Threshold(0), LowerIsWorse: true})
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatal(err)
	}
	m, routes = withUsage(plugin.UsageSpec{PercentKey: "p", WarnAt: plugin.Threshold(0), CriticalAt: plugin.Threshold(10), LowerIsWorse: true})
	if err := plugin.Validate(m, routes); err == nil || !strings.Contains(err.Error(), "is above warnAt") {
		t.Fatalf("a 0 warn threshold must be ordered like any other: %v", err)
	}
	b, err := json.Marshal(plugin.MetricGauge{Key: "free", CriticalAt: plugin.Threshold(0)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"criticalAt":0`) || strings.Contains(string(b), "warnAt") {
		t.Fatalf("gauge JSON = %s; want criticalAt 0 sent and an unset warnAt left out", b)
	}
}

func TestRelativeSeriesThresholdsNeedAThresholdAndAnotherField(t *testing.T) {
	cases := map[string]plugin.MetricSeries{
		"":                 {Key: "used", WarnAt: plugin.Threshold(80), ThresholdOf: "limit"},
		"names the series": {Key: "used", WarnAt: plugin.Threshold(80), ThresholdOf: "used"},
		"without warnAt":   {Key: "used", ThresholdOf: "limit"},
	}
	for want, series := range cases {
		m, routes := sampleManifest()
		m.Tabs = append(m.Tabs, plugin.Panel{
			Key: "metrics", Label: "Metrics", Type: plugin.PanelMetrics,
			Source: &plugin.DataSource{RouteID: "sample.shell", Method: plugin.MethodWS},
			Config: plugin.MetricsConfig{Series: []plugin.MetricSeries{series}},
		})
		err := plugin.Validate(m, routes)
		if want == "" && err != nil {
			t.Errorf("%+v: %v", series, err)
		}
		if want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%+v: %v, want %q", series, err, want)
		}
	}
}
