package grpcplugin

import (
	"io"
	"sync"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// PipeAcceptTimeout bounds how long a brokered conn waits for its peer to open
// the Pipe; a conn nobody dials would otherwise hold its server forever.
const PipeAcceptTimeout = 30 * time.Second

const gracefulStopTimeout = 5 * time.Second

// acceptTimeout is PipeAcceptTimeout, shortened by tests.
var acceptTimeout = PipeAcceptTimeout

// Served is one gRPC server on a brokered id. Stop is idempotent and may come
// before the peer dials, in which case the server stops as soon as it exists.
type Served struct {
	ID uint32

	mu      sync.Mutex
	srv     *grpc.Server
	stopped bool
	done    chan struct{}
}

// Serve registers services on a fresh brokered id until Stop.
func Serve(broker *goplugin.GRPCBroker, register func(*grpc.Server)) *Served {
	sv := &Served{ID: broker.NextId(), done: make(chan struct{})}
	sv.start(broker, register)
	return sv
}

func (sv *Served) start(broker *goplugin.GRPCBroker, register func(*grpc.Server)) {
	plugin.Go("plugin broker serve", func() { broker.AcceptAndServe(sv.ID, sv.serverFor(register)) })
}

func (sv *Served) serverFor(register func(*grpc.Server)) func([]grpc.ServerOption) *grpc.Server {
	return func(opts []grpc.ServerOption) *grpc.Server {
		s := grpc.NewServer(opts...)
		register(s)
		sv.mu.Lock()
		sv.srv = s
		stopped := sv.stopped
		sv.mu.Unlock()
		if stopped {
			plugin.Go("plugin server stop", s.Stop)
		}
		return s
	}
}

// Stop stops the server and every RPC it is serving.
func (sv *Served) Stop() { sv.stop(false) }

// finish stops the server once its RPCs have flushed what they sent, falling
// back to a hard stop if a peer holds it open.
func (sv *Served) finish() { sv.stop(true) }

func (sv *Served) stop(graceful bool) {
	sv.mu.Lock()
	if sv.stopped {
		sv.mu.Unlock()
		return
	}
	sv.stopped = true
	s := sv.srv
	close(sv.done)
	sv.mu.Unlock()
	if s == nil {
		return
	}
	if !graceful {
		s.Stop()
		return
	}
	hard := time.AfterFunc(gracefulStopTimeout, plugin.Guard("plugin server hard stop", s.Stop))
	s.GracefulStop()
	hard.Stop()
}

// Done is closed once Stop has been called.
func (sv *Served) Done() <-chan struct{} { return sv.done }

// ServeConn serves srv for exactly one Pipe on a fresh brokered id. The server
// stops when that Pipe ends, or after PipeAcceptTimeout if the peer never opens
// it; owned resources are closed in the latter case, since no handler runs to
// release them.
func ServeConn(broker *goplugin.GRPCBroker, srv pluginv1.ConnServer, owned ...io.Closer) *Served {
	sv := &Served{ID: broker.NextId(), done: make(chan struct{})}
	once := &onePipe{ConnServer: srv, served: sv, opened: make(chan struct{})}
	sv.start(broker, func(s *grpc.Server) { pluginv1.RegisterConnServer(s, once) })
	time.AfterFunc(acceptTimeout, plugin.Guard("plugin pipe accept timeout", func() {
		select {
		case <-once.opened:
			return
		default:
		}
		sv.Stop()
		for _, c := range owned {
			_ = c.Close()
		}
	}))
	return sv
}

type onePipe struct {
	pluginv1.ConnServer
	served *Served
	opened chan struct{}
	once   sync.Once
}

func (p *onePipe) Pipe(stream pluginv1.Conn_PipeServer) error {
	p.once.Do(func() { close(p.opened) })
	defer plugin.Go("plugin server finish", p.served.finish)
	return p.ConnServer.Pipe(stream)
}
