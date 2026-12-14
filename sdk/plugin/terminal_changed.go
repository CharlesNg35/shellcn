package plugin

import "fmt"

// TerminalChangedOSC is the OSC number a TerminalBridge uses to tell a
// terminal panel that declares TerminalConfig.Changes that the stream changed
// the connection's data, so the panel's sibling views reload.
const TerminalChangedOSC = 7788

// Changed tells the panel that a command run through the stream changed the
// connection's data: the connection's other panels (a key tree, a table)
// refresh. A panel that does not declare TerminalConfig.Changes ignores it.
func (b *TerminalBridge) Changed() error {
	_, err := fmt.Fprintf(b.Output(), "\x1b]%d;\x07", TerminalChangedOSC)
	return err
}
