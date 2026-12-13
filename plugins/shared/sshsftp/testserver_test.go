package sshsftp

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type sshTestServer struct {
	Host      string
	Port      string
	PublicKey ssh.PublicKey

	ln           net.Listener
	serverConfig *ssh.ServerConfig
	done         chan struct{}
	once         sync.Once
	handshakes   atomic.Int64
	// maxSessions, when set, refuses more open sessions per connection, as
	// OpenSSH's MaxSessions does.
	maxSessions int64
	// noForwarding refuses direct-tcpip channels, as AllowTcpForwarding no does.
	noForwarding atomic.Bool
	// silent stops answering global requests, as a black-holed path does.
	silent    atomic.Bool
	requestMu sync.Mutex
	// sessionRequests records every session request type the client sent.
	sessionRequests []string
	connsMu         sync.Mutex
	// conns are the raw connections, registered before the handshake so a
	// drop right after a client connects still cuts that connection.
	conns []net.Conn
}

// dropConnections cuts every live connection, as a network drop or a killed
// sshd would.
func (s *sshTestServer) dropConnections() {
	s.connsMu.Lock()
	conns := s.conns
	s.conns = nil
	s.connsMu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func newSSHServer(t *testing.T, extraHostKeys ...ssh.Signer) *sshTestServer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(meta ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if meta.User() == "u" && string(pass) == "p" {
				return nil, nil
			}
			return nil, errors.New("bad credentials")
		},
	}
	cfg.AddHostKey(signer)
	for _, extra := range extraHostKeys {
		cfg.AddHostKey(extra)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s := &sshTestServer{
		Host: "127.0.0.1", Port: port, PublicKey: signer.PublicKey(),
		ln: ln, serverConfig: cfg, done: make(chan struct{}),
	}
	go s.serve()
	return s
}

func (s *sshTestServer) Close() {
	s.once.Do(func() {
		_ = s.ln.Close()
		close(s.done)
	})
}

func (s *sshTestServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.connsMu.Lock()
		s.conns = append(s.conns, conn)
		s.connsMu.Unlock()
		go s.handleConn(conn)
	}
}

func (s *sshTestServer) handleConn(conn net.Conn) {
	s.handshakes.Add(1)
	sc, chans, reqs, err := ssh.NewServerConn(conn, s.serverConfig)
	if err != nil {
		_ = conn.Close()
		return
	}
	go s.answerGlobal(reqs)
	go func() {
		<-s.done
		_ = sc.Close()
	}()
	var open atomic.Int64
	for ch := range chans {
		if ch.ChannelType() == "direct-tcpip" {
			go s.forward(ch)
			continue
		}
		if ch.ChannelType() != "session" {
			_ = ch.Reject(ssh.UnknownChannelType, "session only")
			continue
		}
		if s.maxSessions > 0 && open.Load() >= s.maxSessions {
			_ = ch.Reject(ssh.ConnectionFailed, "open failed")
			continue
		}
		channel, requests, err := ch.Accept()
		if err != nil {
			continue
		}
		open.Add(1)
		go func() {
			defer open.Add(-1)
			s.handleSession(channel, requests)
		}()
	}
}

func (s *sshTestServer) answerGlobal(reqs <-chan *ssh.Request) {
	for req := range reqs {
		if req.WantReply && !s.silent.Load() {
			_ = req.Reply(false, nil)
		}
	}
}

// forward serves a direct-tcpip channel by dialing the requested address.
func (s *sshTestServer) forward(newCh ssh.NewChannel) {
	if s.noForwarding.Load() {
		_ = newCh.Reject(ssh.Prohibited, "administratively prohibited")
		return
	}
	var target struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(newCh.ExtraData(), &target); err != nil {
		_ = newCh.Reject(ssh.ConnectionFailed, "bad request")
		return
	}
	conn, err := net.Dial("tcp", net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port))))
	if err != nil {
		_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := newCh.Accept()
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	go func() {
		_, _ = io.Copy(ch, conn)
		_ = ch.CloseWrite()
		_ = ch.Close()
	}()
	_, _ = io.Copy(conn, ch)
	_ = conn.Close()
}

func (s *sshTestServer) requests() []string {
	s.requestMu.Lock()
	defer s.requestMu.Unlock()
	return append([]string(nil), s.sessionRequests...)
}

func (s *sshTestServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	for req := range reqs {
		s.requestMu.Lock()
		s.sessionRequests = append(s.sessionRequests, req.Type)
		s.requestMu.Unlock()
		switch req.Type {
		case "pty-req", "window-change":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			_, _ = io.WriteString(ch, "ready\n")
			_, _ = io.Copy(ch, ch)
			return
		case "exec":
			var payload struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			_, _ = io.WriteString(ch, "ran: "+payload.Command+"\n")
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			return
		case "subsystem":
			var payload struct{ Name string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil || payload.Name != "sftp" {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			server, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory("/"))
			if err != nil {
				return
			}
			_ = server.Serve()
			return
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func (s *sshTestServer) config() map[string]any {
	port, _ := strconv.Atoi(s.Port)
	return map[string]any{
		"host": s.Host, "port": port, "user": "u", "auth": "password", "password": "p",
		"host_key": ssh.FingerprintSHA256(s.PublicKey),
	}
}
