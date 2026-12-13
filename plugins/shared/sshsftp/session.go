package sshsftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// maxOverflowClients bounds the extra SSH connections opened when the server
// refuses more sessions on one connection (OpenSSH's MaxSessions defaults to 10).
const maxOverflowClients = 4

// Session holds all mutable per-connection SSH state.
type Session struct {
	client *ssh.Client
	mu     sync.Mutex
	sftp   *sftp.Client
	names  filesystem.IDNames
	// redial opens another authenticated connection to the same host.
	redial   func(context.Context) (*ssh.Client, error)
	poolMu   sync.Mutex
	overflow []*overflowClient
}

type overflowClient struct {
	client    *ssh.Client
	terminals int
}

// NewSession wraps an authenticated SSH client.
func NewSession(client *ssh.Client) *Session {
	return &Session{client: client}
}

func channelRefused(err error) bool {
	var refused *ssh.OpenChannelError
	if !errors.As(err, &refused) {
		return false
	}
	// OpenSSH refuses a session past MaxSessions as ConnectionFailed.
	switch refused.Reason {
	case ssh.ConnectionFailed, ssh.Prohibited, ssh.ResourceShortage:
		return true
	}
	return false
}

// newShellSession opens an SSH session for a terminal. When the server refuses
// another session on the shared connection, the terminal gets one on an extra
// connection, closed again with its last terminal.
func (s *Session) newShellSession(ctx context.Context) (*ssh.Session, func(), error) {
	sshSess, err := s.client.NewSession()
	if err == nil {
		return sshSess, func() {}, nil
	}
	if !channelRefused(err) || s.redial == nil {
		return nil, nil, err
	}
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	for _, extra := range s.overflow {
		if sshSess, err := extra.client.NewSession(); err == nil {
			extra.terminals++
			return sshSess, s.releaseOverflow(extra), nil
		}
	}
	if len(s.overflow) >= maxOverflowClients {
		return nil, nil, err
	}
	client, dialErr := s.redial(ctx)
	if dialErr != nil {
		return nil, nil, dialErr
	}
	sshSess, err = client.NewSession()
	if err != nil {
		_ = client.Close()
		return nil, nil, err
	}
	extra := &overflowClient{client: client, terminals: 1}
	s.overflow = append(s.overflow, extra)
	return sshSess, s.releaseOverflow(extra), nil
}

func (s *Session) releaseOverflow(extra *overflowClient) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			s.poolMu.Lock()
			defer s.poolMu.Unlock()
			extra.terminals--
			if extra.terminals > 0 {
				return
			}
			for i, c := range s.overflow {
				if c == extra {
					s.overflow = append(s.overflow[:i], s.overflow[i+1:]...)
					break
				}
			}
			_ = extra.client.Close()
		})
	}
}

// Unwrap returns the shared SSH/SFTP session from the core session handle.
func Unwrap(sess plugin.Session) (*Session, error) {
	if s, ok := sess.(*Session); ok {
		return s, nil
	}
	type sessionGetter interface {
		Session() plugin.Session
	}
	if h, ok := sess.(sessionGetter); ok {
		if s, ok := h.Session().(*Session); ok {
			return s, nil
		}
	}
	return nil, fmt.Errorf("%w: SSH/SFTP session unavailable", plugin.ErrUnavailable)
}

// Filesystem opens SFTP lazily over the existing SSH client.
func (s *Session) Filesystem() (*sftp.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sftp != nil {
		return s.sftp, nil
	}
	client, err := sftp.NewClient(s.client)
	if err != nil {
		return nil, fmt.Errorf("%w: open sftp subsystem: %v", plugin.ErrUnavailable, err)
	}
	s.sftp = client
	return client, nil
}

func (s *Session) HealthCheck(context.Context) error {
	_, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil)
	return err
}

func (s *Session) OpenChannel(ctx context.Context, req plugin.ChannelRequest) (plugin.Channel, error) {
	switch req.Kind {
	case plugin.StreamTerminal:
		return s.openTerminal(ctx, req.Params)
	default:
		return nil, plugin.ErrNotSupported
	}
}

func (s *Session) Close() error {
	s.mu.Lock()
	fs := s.sftp
	s.sftp = nil
	s.mu.Unlock()
	var err error
	if fs != nil {
		err = fs.Close()
	}
	s.poolMu.Lock()
	overflow := s.overflow
	s.overflow = nil
	s.poolMu.Unlock()
	for _, extra := range overflow {
		_ = extra.client.Close()
	}
	if cerr := s.client.Close(); cerr != nil && err == nil {
		err = cerr
	}
	return err
}

func (s *Session) openTerminal(ctx context.Context, params map[string]string) (plugin.Channel, error) {
	sshSess, release, err := s.newShellSession(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: open terminal: %v", plugin.ErrUnavailable, err)
	}
	ch, err := startShell(ctx, sshSess, params)
	if err != nil {
		_ = sshSess.Close()
		release()
		return nil, err
	}
	ch.release = release
	return ch, nil
}

func startShell(ctx context.Context, sshSess *ssh.Session, params map[string]string) (*terminalChannel, error) {
	stdin, err := sshSess.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := sshSess.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := sshSess.StderrPipe()
	if err != nil {
		return nil, err
	}
	cols, rows := terminalSize(params)
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sshSess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		return nil, fmt.Errorf("%w: request pty: %v", plugin.ErrUnavailable, err)
	}
	if err := sshSess.Shell(); err != nil {
		return nil, fmt.Errorf("%w: start shell: %v", plugin.ErrUnavailable, err)
	}
	outR, outW := io.Pipe()
	ch := &terminalChannel{
		ctx:     ctx,
		session: sshSess,
		stdin:   stdin,
		out:     outR,
		outW:    outW,
		done:    make(chan struct{}),
	}
	go ch.copyOutput(stdout, stderr)
	return ch, nil
}

func terminalSize(params map[string]string) (int, int) {
	cols := intParam(params, "cols", 80)
	rows := intParam(params, "rows", 24)
	return cols, rows
}

func intParam(params map[string]string, key string, fallback int) int {
	var n int
	if _, err := fmt.Sscanf(params[key], "%d", &n); err != nil || n <= 0 {
		return fallback
	}
	return n
}

type terminalChannel struct {
	ctx     context.Context
	session *ssh.Session
	stdin   io.WriteCloser
	out     *io.PipeReader
	outW    *io.PipeWriter
	done    chan struct{}
	once    sync.Once
	release func()
}

func (c *terminalChannel) Kind() plugin.StreamKind { return plugin.StreamTerminal }

func (c *terminalChannel) Read(p []byte) (int, error) {
	return c.out.Read(p)
}

func (c *terminalChannel) Write(p []byte) (int, error) {
	return c.stdin.Write(p)
}

func (c *terminalChannel) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return c.session.WindowChange(rows, cols)
}

func (c *terminalChannel) Close() error {
	var err error
	c.once.Do(func() {
		_ = c.stdin.Close()
		_ = c.session.Close()
		err = c.out.Close()
		<-c.done
		if c.release != nil {
			c.release()
		}
	})
	return err
}

func (c *terminalChannel) copyOutput(readers ...io.Reader) {
	defer close(c.done)
	var wg sync.WaitGroup
	for _, r := range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(c.outW, r)
		}()
	}
	wait := make(chan error, 1)
	go func() { wait <- c.session.Wait() }()
	select {
	case <-c.ctx.Done():
	case err := <-wait:
		if err != nil && !errors.Is(err, io.EOF) {
			_ = c.outW.CloseWithError(err)
			wg.Wait()
			return
		}
	}
	wg.Wait()
	_ = c.outW.Close()
}
