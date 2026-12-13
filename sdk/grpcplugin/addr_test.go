package grpcplugin

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

// webproxy believes forwarded headers only from this exact peer address.
func TestBrokerConnAddressIsTheTrustedPeer(t *testing.T) {
	if got := (&streamConn{}).RemoteAddr().String(); got != webproxy.BrokerPeer {
		t.Fatalf("broker conn RemoteAddr = %q, webproxy trusts %q", got, webproxy.BrokerPeer)
	}
}
