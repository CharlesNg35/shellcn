package redis

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

var dialogFrame = regexp.MustCompile(fmt.Sprintf("\x1b\\]%d;([A-Za-z0-9+/=]+)\x07", plugin.TerminalConfirmOSC))

type dialogPrompt struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Command string `json:"command"`
	Phrase  string `json:"phrase"`
	Danger  bool   `json:"danger"`
	Settled bool   `json:"settled"`
}

// dialogOSC starts every confirmation frame, prompt or settle. A prompt is
// written once Confirm waits, so counting frames syncs a test with it.
var dialogOSC = fmt.Sprintf("\x1b]%d;", plugin.TerminalConfirmOSC)

func (c *liveConsole) prompts() []dialogPrompt {
	c.t.Helper()
	var out []dialogPrompt
	for _, m := range dialogFrame.FindAllStringSubmatch(c.client.output(), -1) {
		raw, err := base64.StdEncoding.DecodeString(m[1])
		if err != nil {
			c.t.Fatal(err)
		}
		var p dialogPrompt
		if err := json.Unmarshal(raw, &p); err != nil {
			c.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func (c *liveConsole) answerDialog(id string, ok bool, phrase string) {
	c.t.Helper()
	raw, _ := json.Marshal(plugin.TerminalControl{Type: plugin.TerminalControlConfirm, ID: id, OK: ok, Phrase: phrase})
	c.send("\x00" + string(raw))
}

func TestConsoleAsksThroughTheDialogWhenThePanelHasOne(t *testing.T) {
	c := startConsoleWith(t, true)
	c.send("SET k v\r")
	c.waitFor("Waiting for your answer in the dialog; Ctrl+C cancels.", 1)
	c.waitFor(dialogOSC, 1)
	prompts := c.prompts()
	if len(prompts) != 1 || prompts[0].Title != "Run SET?" || prompts[0].Command != "SET k v" || prompts[0].Danger {
		t.Fatalf("prompt = %+v", prompts)
	}
	c.answerDialog(prompts[0].ID, true, "")
	c.waitFor("OK", 1)

	c.send("FLUSHDB\r")
	c.waitFor("Waiting for your answer in the dialog; Ctrl+C cancels.", 2)
	c.waitFor(dialogOSC, 3)
	prompts = c.prompts()
	flush := prompts[len(prompts)-1]
	if flush.Phrase != "FLUSHDB" || !flush.Danger || flush.Settled {
		t.Fatalf("dangerous prompt = %+v", flush)
	}
	c.answerDialog(flush.ID, false, "")
	c.waitFor("Cancelled.", 1)

	// A prompt the panel never shows must not wedge the console.
	c.send("DEL k\r")
	// The fifth frame is this prompt: Confirm is waiting once it is written.
	c.waitFor(dialogOSC, 5)
	c.send("\x03")
	c.waitFor("Cancelled.", 2)

	ran, out := c.finish()
	if !slices.Equal(ran, []string{"SET k v"}) {
		t.Fatalf("ran %q\n%s", ran, out)
	}
	settled := 0
	for _, p := range c.prompts() {
		if p.Settled {
			settled++
		}
	}
	if settled != 3 {
		t.Fatalf("each prompt should be settled once, got %d", settled)
	}
}
