package grpcplugin

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

// brokerPlugin hands both ends' brokers to the test.
type brokerPlugin struct {
	goplugin.NetRPCUnsupportedPlugin
	served chan *goplugin.GRPCBroker
}

func (p *brokerPlugin) GRPCServer(b *goplugin.GRPCBroker, _ *grpc.Server) error {
	p.served <- b
	return nil
}

func (p *brokerPlugin) GRPCClient(_ context.Context, b *goplugin.GRPCBroker, _ *grpc.ClientConn) (any, error) {
	return b, nil
}

func brokers(t *testing.T) (serving, dialing *goplugin.GRPCBroker) {
	t.Helper()
	p := &brokerPlugin{served: make(chan *goplugin.GRPCBroker, 1)}
	client, _ := goplugin.TestPluginGRPCConn(t, false, map[string]goplugin.Plugin{"b": p})
	t.Cleanup(func() { _ = client.Close() })
	raw, err := client.Dispense("b")
	if err != nil {
		t.Fatal(err)
	}
	return <-p.served, raw.(*goplugin.GRPCBroker)
}

func TestServeConnStopsWhenItsPipeEnds(t *testing.T) {
	serving, dialing := brokers(t)
	sv := ServeConn(serving, NewPipeServer(func(_ context.Context, conn net.Conn) error {
		_, err := io.Copy(conn, conn)
		return err
	}))
	conn, err := DialConn(dialing, sv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
	_ = conn.Close()
	select {
	case <-sv.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the brokered server outlived its pipe")
	}
}

func TestServeStoppedBeforeDialRefusesThePeer(t *testing.T) {
	serving, dialing := brokers(t)
	sv := ServeConn(serving, NewPipeServer(func(context.Context, net.Conn) error { return nil }))
	sv.Stop()
	sv.Stop()
	conn, err := DialConn(dialing, sv.ID)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("a stopped server still served the pipe")
	}
}

type closeRecorder struct{ closed chan struct{} }

func (c *closeRecorder) Close() error { close(c.closed); return nil }

func TestServeConnStopsAConnNobodyOpens(t *testing.T) {
	acceptTimeout = 100 * time.Millisecond
	t.Cleanup(func() { acceptTimeout = PipeAcceptTimeout })
	serving, _ := brokers(t)
	owned := &closeRecorder{closed: make(chan struct{})}
	sv := ServeConn(serving, NewPipeServer(func(context.Context, net.Conn) error { return nil }), owned)
	for _, ch := range []<-chan struct{}{sv.Done(), owned.closed} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("an unopened conn kept its server or its resources")
		}
	}
}
