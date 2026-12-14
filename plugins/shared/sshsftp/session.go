package sshsftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Session holds all mutable per-connection SSH state.
type Session struct {
	mu          sync.Mutex
	sftp        *sftp.Client
	sftpSession *ssh.Session
	sftpRelease func()
	// sftpGone is closed once the SFTP client's channel has shut down.
	sftpGone chan struct{}
	names    filesystem.IDNames
	listings filesystem.Snapshots

	// redial opens another authenticated connection to the same host.
	redial func(context.Context) (*ssh.Client, error)
	// storage is the connection's plugin storage, for the saved web tunnels.
	storage plugin.Storage
	// tunnels pools one HTTP transport per web tunnel target. Guarded by mu.
	tunnels map[string]*http.Transport
	// jump is the hop every connection is dialed through, if any.
	jump *jumpHop
	// alive is the keepalive every pooled connection runs.
	alive keepalive
	// ctx ends when the session closes, aborting the dials it owns.
	ctx           context.Context
	cancel        context.CancelFunc
	poolMu        sync.Mutex
	primary       *pooledClient
	overflow      []*pooledClient
	perConnection int
	// dialing counts extra connections being dialed, so concurrent opens
	// never exceed maxOverflowClients.
	dialing int
	// dialed is closed when an in-flight dial finishes, waking opens that
	// found every connection slot reserved.
	dialed      chan struct{}
	primaryDial *dialCall
	closed      bool
}

// NewSession wraps an authenticated SSH client.
func NewSession(client *ssh.Client) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{primary: newPooledClient(client), ctx: ctx, cancel: cancel}
}

// Unwrap returns the shared SSH/SFTP session from the core session handle.
func Unwrap(sess plugin.Session) (*Session, error) {
	return plugin.SessionAs[*Session](sess, fmt.Errorf("%w: SSH/SFTP session unavailable", plugin.ErrUnavailable))
}

// Filesystem opens SFTP lazily on a pooled session channel, and again after
// the channel it used has gone (a dropped connection).
func (s *Session) Filesystem() (*sftp.Client, error) {
	if client := s.openSFTP(); client != nil {
		return client, nil
	}
	// The channel opens without s.mu, so a redial behind it never holds up
	// Close or another file browser call.
	sshSess, release, err := s.openChannel(s.ctx)
	if err != nil {
		var mismatch *hostKeyChangedError
		if errors.As(err, &mismatch) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: open the file browser: %s", plugin.ErrUnavailable, plugin.UserMessage(err))
	}
	client, err := startSFTP(sshSess)
	if err != nil {
		_ = sshSess.Close()
		release()
		return nil, fmt.Errorf("%w: open the file browser: %w", plugin.ErrUnavailable, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.liveSFTP(); current != nil || s.ctx.Err() != nil {
		_ = client.Close()
		_ = sshSess.Close()
		release()
		if current == nil {
			return nil, errConnectionLost
		}
		return current, nil
	}
	gone := make(chan struct{})
	plugin.Go("sftp client wait", func() {
		defer close(gone)
		_ = client.Wait()
	})
	s.sftp, s.sftpSession, s.sftpRelease, s.sftpGone = client, sshSess, release, gone
	return client, nil
}

func (s *Session) openSFTP() *sftp.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.liveSFTP()
}

// liveSFTP returns the open SFTP client, dropping one whose channel has gone
// (a dropped connection). Callers hold s.mu.
func (s *Session) liveSFTP() *sftp.Client {
	if s.sftp == nil {
		return nil
	}
	select {
	case <-s.sftpGone:
		_ = s.dropSFTP()
		return nil
	default:
		return s.sftp
	}
}

func startSFTP(sshSess *ssh.Session) (*sftp.Client, error) {
	stdin, err := sshSess.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := sshSess.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := sshSess.RequestSubsystem("sftp"); err != nil {
		return nil, fmt.Errorf("the server has no SFTP subsystem: %w", err)
	}
	return sftp.NewClientPipe(stdout, stdin)
}

// dropSFTP closes the SFTP client and frees its channel. Callers hold s.mu.
func (s *Session) dropSFTP() error {
	if s.sftp == nil {
		return nil
	}
	err := s.sftp.Close()
	_ = s.sftpSession.Close()
	s.sftpRelease()
	s.sftp, s.sftpSession, s.sftpRelease, s.sftpGone = nil, nil, nil, nil
	return err
}

// HealthCheck passes while any pooled connection answers, so a dropped
// primary never ends terminals still running on extra connections; that
// primary is redialed in the background instead.
func (s *Session) HealthCheck(context.Context) error {
	primary, live := s.liveConnections()
	err := errConnectionLost
	for _, pc := range live {
		if _, _, err = pc.client.SendRequest("keepalive@openssh.com", true, nil); err == nil {
			if pc != primary {
				plugin.Go("ssh primary replace", func() { _ = s.replacePrimary(s.ctx, primary) })
			}
			return nil
		}
	}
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
	// Cancelling first aborts dials in flight and keeps a racing Filesystem
	// from installing a client after the drop below.
	s.cancel()
	s.mu.Lock()
	err := s.dropSFTP()
	for _, tr := range s.tunnels {
		tr.CloseIdleConnections()
	}
	s.mu.Unlock()
	if cerr := s.closePool(); cerr != nil && err == nil {
		err = cerr
	}
	if s.jump != nil {
		_ = s.jump.Close()
	}
	return err
}

func (s *Session) openTerminal(ctx context.Context, params map[string]string) (plugin.Channel, error) {
	sshSess, release, err := s.openChannel(ctx)
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("%w: request pty: %w", plugin.ErrUnavailable, err)
	}
	if err := sshSess.Shell(); err != nil {
		return nil, fmt.Errorf("%w: start shell: %w", plugin.ErrUnavailable, err)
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
	plugin.Go("ssh shell output", func() { ch.copyOutput(stdout, stderr) })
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
		plugin.Go("ssh output copy", func() {
			defer wg.Done()
			_, _ = io.Copy(c.outW, r)
		})
	}
	wait := plugin.GoErr("ssh session wait", c.session.Wait)
	select {
	case <-c.ctx.Done():
	case err := <-wait:
		if err != nil && !errors.Is(err, io.EOF) {
			_ = c.outW.CloseWithError(shellEnded(err))
			wg.Wait()
			return
		}
	}
	wg.Wait()
	_ = c.outW.Close()
}

// shellEnded words why a shell's session ended for the person at the terminal.
func shellEnded(err error) error {
	var missing *ssh.ExitMissingError
	if errors.As(err, &missing) {
		return errConnectionLost
	}
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		if exit.Signal() != "" {
			return fmt.Errorf("the shell was ended by signal %s", exit.Signal())
		}
		return fmt.Errorf("the shell exited with status %d", exit.ExitStatus())
	}
	return err
}
