package plugin_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestWriteLogLineFormat(t *testing.T) {
	at := time.Date(2026, 12, 13, 7, 0, 1, 500_000_000, time.FixedZone("x", 3600))
	cases := []struct {
		line plugin.LogLine
		want string
	}{
		{plugin.LogLine{At: at, Text: "ready"}, "2026-12-13T06:00:01.5Z ready\n"},
		{plugin.LogLine{Source: "pod-a", At: at, Text: "a\nb\r\nc\rd"}, `[pod-a] 2026-12-13T06:00:01.5Z a\nb\nc\rd` + "\n"},
		{plugin.LogLine{Text: "plain"}, "plain\n"},
		{plugin.LogLine{Source: "x]\ny", Text: "t"}, "[x) y] t\n"},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		if err := plugin.WriteLogLine(&buf, c.line); err != nil {
			t.Fatal(err)
		}
		if buf.String() != c.want {
			t.Errorf("WriteLogLine(%+v) = %q, want %q", c.line, buf.String(), c.want)
		}
	}
}

func TestConnectConfigBoolOr(t *testing.T) {
	c := plugin.ConnectConfig{Config: map[string]any{"off": false, "on": true, "text": "true"}}
	if c.BoolOr("off", true) || !c.BoolOr("on", false) || !c.BoolOr("missing", true) || c.BoolOr("text", false) {
		t.Fatal("BoolOr must return set booleans and fall back to the default otherwise")
	}
}
