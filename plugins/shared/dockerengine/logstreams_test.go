package dockerengine

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestLogStreamsPickTheRequestedOutput(t *testing.T) {
	for stream, want := range map[string][2]bool{
		"":       {true, true},
		"all":    {true, true},
		"stdout": {true, false},
		"stderr": {false, true},
		"bogus":  {true, true},
	} {
		if out, errs := logStreams(stream); out != want[0] || errs != want[1] {
			t.Errorf("logStreams(%q) = %v, %v; want %v", stream, out, errs, want)
		}
	}
}

func TestLogPanelsOfferTheOutputControl(t *testing.T) {
	found := 0
	for _, r := range (Engine{Prefix: "docker", Title: "Docker"}).Resources() {
		for _, tab := range r.Detail.Tabs {
			cfg, ok := tab.Config.(plugin.LogStreamConfig)
			if !ok {
				continue
			}
			found++
			if len(cfg.Controls) != 1 || cfg.Controls[0].Param != "stream" || len(cfg.Controls[0].Options) != 3 {
				t.Errorf("%s logs controls = %+v", r.Kind, cfg.Controls)
			}
		}
	}
	if found != 2 {
		t.Fatalf("log panels = %d, want the container and compose logs", found)
	}
}
