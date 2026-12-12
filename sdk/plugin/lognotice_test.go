package plugin

import (
	"bytes"
	"testing"
)

func TestWriteLogNoticeWritesOneMarkedLine(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteLogNotice(&buf, "No pods found for %s.\nretry later", "deployments/web"); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "\x1eNo pods found for deployments/web. retry later\n"; got != want {
		t.Fatalf("notice = %q, want %q", got, want)
	}
}
