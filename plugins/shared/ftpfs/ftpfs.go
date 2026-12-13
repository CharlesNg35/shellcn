// Package ftpfs adapts github.com/jlaffaye/ftp to ShellCN's shared file browser.
package ftpfs

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	ftplib "github.com/jlaffaye/ftp"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	DefaultFTPPort  = 21
	DefaultFTPSPort = 990
)

type TLSMode string

const (
	TLSNone     TLSMode = "none"
	TLSExplicit TLSMode = "explicit"
	TLSImplicit TLSMode = "implicit"
)

type Options struct {
	Host      string
	Port      int
	Auth      string
	Username  string
	Password  string
	RootPath  string
	TLSMode   TLSMode
	VerifyTLS bool
	// PassiveMin and PassiveMax bound the data ports the server may offer;
	// zero leaves that end open.
	PassiveMin  int
	PassiveMax  int
	DisableEPSV bool
}

type Session struct {
	client *Client
}

func NewSession(client *Client) *Session {
	return &Session{client: client}
}

func (s *Session) Filesystem() (filesystem.Client, error) {
	return s.client, nil
}

func (s *Session) HealthCheck(context.Context) error {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.client.conn.NoOp()
}

func (s *Session) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}

func (s *Session) Close() error {
	s.client.closeLister()
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.client.conn.Quit()
}

type Client struct {
	mu   sync.Mutex
	conn *ftplib.ServerConn
	root string
	// dial opens an extra logged-in session for transfers that cannot share
	// the main control connection.
	dial func(context.Context, ...ftplib.DialOption) (*ftplib.ServerConn, error)
	// lister is a second session that lists with LIST -a, opened on first use
	// on servers whose machine listings (MLSD) follow links.
	listerMu sync.Mutex
	lister   *ftplib.ServerConn
	info     *connInfo
}

type ftpControlConn struct {
	net.Conn
}

func (c ftpControlConn) SetDeadline(t time.Time) error {
	return c.SetReadDeadline(t)
}

func (c ftpControlConn) Write(b []byte) (int, error) {
	_ = c.Conn.SetDeadline(time.Time{})
	return c.Conn.Write(b)
}

// clientTLSConfig shares one session cache between the control connection and
// every data connection: servers such as vsftpd (require_ssl_reuse) refuse a
// data channel that does not resume the control channel's TLS session.
func clientTLSConfig(opts Options, info *connInfo) *tls.Config {
	if opts.TLSMode == TLSNone {
		return nil
	}
	return &tls.Config{
		ServerName:         opts.Host,
		InsecureSkipVerify: !opts.VerifyTLS,
		ClientSessionCache: tls.NewLRUClientSessionCache(8),
		VerifyConnection: func(cs tls.ConnectionState) error {
			info.recordTLS(cs)
			return nil
		},
	}
}

func Connect(ctx context.Context, cfg plugin.ConnectConfig, opts Options) (plugin.Session, error) {
	if err := normalizeOptions(cfg, &opts); err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	info := &connInfo{opts: opts}
	tlsConfig := clientTLSConfig(opts, info)
	dial := func(network, address string) (net.Conn, error) {
		if address != addr {
			if err := checkDataPort(address, opts); err != nil {
				return nil, err
			}
		}
		dialCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		conn, err := cfg.Net.DialContext(dialCtx, network, address)
		if err != nil {
			return nil, err
		}
		if tlsConfig != nil && (opts.TLSMode == TLSImplicit || address != addr) {
			conn = tls.Client(conn, tlsConfig)
		}
		if address == addr {
			return ftpControlConn{Conn: conn}, nil
		}
		return conn, nil
	}
	login := func(ctx context.Context, extra ...ftplib.DialOption) (*ftplib.ServerConn, error) {
		ftpOpts := []ftplib.DialOption{
			ftplib.DialWithContext(ctx),
			ftplib.DialWithDialFunc(dial),
			ftplib.DialWithTimeout(15 * time.Second),
			ftplib.DialWithShutTimeout(10 * time.Second),
			ftplib.DialWithDisabledEPSV(opts.DisableEPSV),
		}
		if opts.TLSMode == TLSImplicit {
			ftpOpts = append(ftpOpts, ftplib.DialWithTLS(tlsConfig))
		} else if opts.TLSMode != TLSNone {
			ftpOpts = append(ftpOpts, ftplib.DialWithExplicitTLS(tlsConfig))
		}
		conn, err := ftplib.Dial(addr, append(ftpOpts, extra...)...)
		if err != nil {
			return nil, fmt.Errorf("%w: dial ftp target: %w", plugin.ErrUnavailable, err)
		}
		if err := conn.Login(opts.Username, opts.Password); err != nil {
			_ = conn.Quit()
			return nil, plugin.LoginError("ftp login failed", err)
		}
		return conn, nil
	}
	conn, err := login(ctx)
	if err != nil {
		return nil, err
	}
	return NewSession(&Client{conn: conn, root: opts.RootPath, dial: login, info: info}), nil
}

func normalizeOptions(cfg plugin.ConnectConfig, opts *Options) error {
	opts.Host = strings.TrimSpace(opts.Host)
	if opts.Host == "" {
		opts.Host = strings.TrimSpace(cfg.String("host"))
	}
	if opts.Host == "" {
		return fmt.Errorf("%w: host is required", plugin.ErrInvalidInput)
	}
	if opts.Port == 0 {
		if port, ok := cfg.Int("port"); ok {
			opts.Port = port
		}
	}
	if opts.Port == 0 {
		opts.Port = DefaultFTPPort
		if opts.TLSMode == TLSImplicit {
			opts.Port = DefaultFTPSPort
		}
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return fmt.Errorf("%w: port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	opts.Auth = strings.TrimSpace(cfg.String("auth"))
	if opts.Auth == "" {
		opts.Auth = "password"
	}
	opts.Username = strings.TrimSpace(cfg.String("username"))
	opts.Password = cfg.String("password")
	switch opts.Auth {
	case "password":
	case "credential":
		if identity := cfg.CredentialValueFor(plugin.CredentialRefField, "username"); identity != "" {
			opts.Username = identity
		}
		if secret := cfg.CredentialValueFor(plugin.CredentialRefField, "password"); secret != "" {
			opts.Password = secret
		}
	case "anonymous":
		opts.Username = "anonymous"
		opts.Password = "anonymous@"
	default:
		return fmt.Errorf("%w: unsupported authentication method %q", plugin.ErrInvalidInput, opts.Auth)
	}
	if opts.Username == "" {
		return fmt.Errorf("%w: username is required", plugin.ErrInvalidInput)
	}
	if opts.Auth != "anonymous" && opts.Password == "" {
		return fmt.Errorf("%w: password is required", plugin.ErrInvalidInput)
	}
	opts.RootPath = strings.TrimSpace(cfg.String("root_path"))
	if opts.RootPath == "" {
		opts.RootPath = "/"
	}
	opts.VerifyTLS = cfg.BoolOr("verify_tls", opts.VerifyTLS)
	opts.DisableEPSV = !cfg.BoolOr("epsv", true)
	return passiveRange(cfg, opts)
}

func (c *Client) Home(context.Context) (string, error) {
	return c.root, nil
}

func (c *Client) ReadDir(_ context.Context, p string) ([]os.FileInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := c.conn.List(p)
	if err != nil {
		return nil, err
	}
	infos := make([]os.FileInfo, 0, len(entries))
	for _, entry := range entries {
		infos = append(infos, ftpInfo{entry: entry})
	}
	return infos, nil
}

func (c *Client) Stat(_ context.Context, p string) (os.FileInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, err := c.conn.GetEntry(p)
	if err == nil {
		entry.Name = path.Base(p)
		return ftpInfo{entry: entry}, nil
	}
	parent := path.Dir(p)
	base := path.Base(p)
	entries, listErr := c.conn.List(parent)
	if listErr != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Name == base {
			return ftpInfo{entry: entry}, nil
		}
	}
	return nil, os.ErrNotExist
}

// Lstat confirms a folder against a LIST of its parent: MLST and MLSD follow
// links on some servers, while LIST shows the link itself.
func (c *Client) Lstat(ctx context.Context, p string) (os.FileInfo, error) {
	info, err := c.Stat(ctx, p)
	if err != nil || !info.IsDir() || path.Dir(p) == p {
		return info, err
	}
	entries, err := c.listWithLinks(ctx, path.Dir(p))
	if err != nil {
		return nil, fmt.Errorf("%w: could not check whether %s is a link: %v", plugin.ErrUnavailable, path.Base(p), err) //nolint:errorlint // a failed link check is unavailable whatever the server answered
	}
	listed, ok := listedEntry(entries, path.Base(p))
	if !ok {
		return nil, fmt.Errorf("%w: could not confirm that %s is a folder and not a link", plugin.ErrUnavailable, path.Base(p))
	}
	return listed, nil
}

func (c *Client) listWithLinks(ctx context.Context, dir string) ([]*ftplib.Entry, error) {
	c.mu.Lock()
	machine := c.conn.IsTimePreciseInList()
	if !machine {
		defer c.mu.Unlock()
		return c.conn.List(dir)
	}
	c.mu.Unlock()
	c.listerMu.Lock()
	defer c.listerMu.Unlock()
	if c.lister == nil {
		if c.dial == nil {
			return nil, plugin.ErrNotSupported
		}
		lister, err := c.dial(ctx, ftplib.DialWithForceListHidden(true))
		if err != nil {
			return nil, err
		}
		c.lister = lister
	}
	entries, err := c.lister.List(dir)
	if err != nil {
		_ = c.lister.Quit()
		c.lister = nil
	}
	return entries, err
}

func (c *Client) closeLister() {
	c.listerMu.Lock()
	defer c.listerMu.Unlock()
	if c.lister != nil {
		_ = c.lister.Quit()
		c.lister = nil
	}
}

// listedEntry finds name in a LIST. Link lines read "name -> target" and the
// parser splits them at the first arrow, so a link whose own name holds an
// arrow is matched on the whole line; any link that could be the entry wins.
// Not finding it at all is reported, never guessed.
func listedEntry(entries []*ftplib.Entry, name string) (os.FileInfo, bool) {
	var exact *ftplib.Entry
	for _, entry := range entries {
		if entry.Type == ftplib.EntryTypeLink {
			if entry.Name == name || strings.HasPrefix(entry.Name+" -> "+entry.Target, name+" -> ") {
				return ftpInfo{entry: entry}, true
			}
			continue
		}
		if entry.Name == name {
			exact = entry
		}
	}
	if exact == nil {
		return nil, false
	}
	return ftpInfo{entry: exact}, true
}

func (c *Client) Open(_ context.Context, p string) (io.ReadCloser, error) {
	c.mu.Lock()
	r, err := c.conn.Retr(p)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	return &lockedReadCloser{ReadCloser: r, unlock: c.mu.Unlock}, nil
}

// OpenRange reads from offset via REST/RETR; the single connection is held until
// Close, so ranged reads serialize.
func (c *Client) OpenRange(_ context.Context, p string, offset, _ int64) (io.ReadCloser, error) {
	if offset < 0 {
		offset = 0
	}
	c.mu.Lock()
	r, err := c.conn.RetrFrom(p, uint64(offset))
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	return &lockedReadCloser{ReadCloser: r, unlock: c.mu.Unlock}, nil
}

func (c *Client) Write(_ context.Context, p string, r io.Reader) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return storError(c.conn.Stor(p, r))
}

// storError reports a refused upload as a permission refusal. Servers answer
// STOR with 550 or 553 when the folder may not take a new file (vsftpd: "553
// Could not create file."); elsewhere 550 still means not found.
func storError(err error) error {
	var protoErr *textproto.Error
	if errors.As(err, &protoErr) && (protoErr.Code == 550 || protoErr.Code == 553) {
		return fmt.Errorf("%w: %s", plugin.ErrForbidden, protoErr.Msg)
	}
	return err
}

func (c *Client) Mkdir(_ context.Context, p string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.MakeDir(p)
}

func (c *Client) Rename(_ context.Context, from, to string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.Rename(from, to)
}

// Move renames src to dst (RNFR/RNTO).
func (c *Client) Move(_ context.Context, src, dst string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.Rename(src, dst)
}

// CopyFile streams src to dst. One FTP control connection carries one data
// transfer at a time, so the upload runs on a second login; when the server
// refuses another session the file is spooled to a temporary file on disk
// rather than held in memory.
func (c *Client) CopyFile(ctx context.Context, src, dst string) error {
	if c.dial != nil {
		if second, err := c.dial(ctx); err == nil {
			defer func() { _ = second.Quit() }()
			r, err := c.Open(ctx, src)
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()
			return storError(second.Stor(dst, r))
		}
	}
	return c.copyThroughTempFile(ctx, src, dst)
}

func (c *Client) copyThroughTempFile(ctx context.Context, src, dst string) error {
	tmp, err := os.CreateTemp("", "shellcn-ftp-copy-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	r, err := c.Open(ctx, src)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(tmp, r)
	closeErr := r.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return c.Write(ctx, dst, tmp)
}

func (c *Client) Remove(_ context.Context, p string, isDir bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if isDir {
		return c.conn.RemoveDir(p)
	}
	return c.conn.Delete(p)
}

func (c *Client) MapError(err error) error {
	var protoErr *textproto.Error
	if errors.As(err, &protoErr) {
		switch protoErr.Code {
		case 530:
			return plugin.ErrUnauthorized
		case 550:
			return plugin.ErrNotFound
		case 553:
			return plugin.ErrInvalidInput
		}
	}
	return nil
}

type ftpInfo struct {
	entry *ftplib.Entry
}

func (i ftpInfo) Name() string {
	return i.entry.Name
}

func (i ftpInfo) Size() int64 {
	return int64(i.entry.Size)
}

func (i ftpInfo) Mode() os.FileMode {
	switch i.entry.Type {
	case ftplib.EntryTypeFolder:
		return os.ModeDir | 0o755
	case ftplib.EntryTypeLink:
		return os.ModeSymlink | 0o777
	default:
		return 0o644
	}
}

func (i ftpInfo) ModTime() time.Time {
	return i.entry.Time
}

func (i ftpInfo) IsDir() bool {
	return i.entry.Type == ftplib.EntryTypeFolder
}

func (i ftpInfo) Sys() any {
	return i.entry
}

type lockedReadCloser struct {
	io.ReadCloser
	once   sync.Once
	unlock func()
}

func (r *lockedReadCloser) Close() error {
	err := r.ReadCloser.Close()
	r.once.Do(r.unlock)
	return err
}
