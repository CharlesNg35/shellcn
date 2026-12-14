package pvefake

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/coder/websocket"
)

// TermTicket is the one-shot ticket every termproxy call hands out; the
// vncwebsocket accepts only "root@pam:" + TermTicket as its first frame.
const TermTicket = "PVEVNC:FAKE::termticket"

func (s *Server) termRoutes(h func(string, http.HandlerFunc)) {
	h("POST /nodes/{node}/termproxy", s.termProxy)
	h("POST /nodes/{node}/lxc/{vmid}/termproxy", s.termProxy)
	h("GET /nodes/{node}/vncwebsocket", s.termSocket)
	h("GET /nodes/{node}/lxc/{vmid}/vncwebsocket", s.termSocket)
}

// termHost is the shell's hostname: the node, or the container, which must be
// running, as on a real PVE.
func termHost(r *http.Request) (string, error) {
	vmid := r.PathValue("vmid")
	if vmid == "" {
		return r.PathValue("node"), nil
	}
	g, ok := findGuest("lxc", vmid)
	if !ok {
		return "", fmt.Errorf("configuration file 'nodes/%s/lxc/%s.conf' does not exist", node, vmid)
	}
	if !g.running() {
		return "", fmt.Errorf("CT %s not running", vmid)
	}
	return g.name, nil
}

// TermPort is the port termproxy reports; the vncwebsocket requires it back.
const TermPort = 5900

func (s *Server) termProxy(w http.ResponseWriter, r *http.Request) {
	if _, err := termHost(r); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	Write(w, map[string]any{"port": TermPort, "ticket": TermTicket, "user": "root@pam", "upid": UPID})
}

func (s *Server) termSocket(w http.ResponseWriter, r *http.Request) {
	host, err := termHost(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	q := r.URL.Query()
	if q.Get("port") != strconv.Itoa(TermPort) {
		http.Error(w, "parameter verification failed: port", http.StatusBadRequest)
		return
	}
	if q.Get("vncticket") != TermTicket {
		http.Error(w, "invalid vncticket", http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	ctx := r.Context()
	sh := &shell{host: host, rows: 24, cols: 80}
	if !sh.authenticate(ctx, c) {
		_ = c.Close(websocket.StatusPolicyViolation, "authentication failed")
		return
	}
	// termproxy writes "OK" to a byte stream, so the first prompt can share its frame.
	if sh.send(ctx, c, append([]byte("OK"), sh.prompt()...)) != nil {
		return
	}
	for {
		_, msg, err := c.Read(ctx)
		if err != nil {
			return
		}
		out, exit, ok := sh.feed(msg)
		if len(out) > 0 && sh.send(ctx, c, out) != nil {
			return
		}
		if !ok {
			_ = c.Close(websocket.StatusProtocolError, "malformed frame")
			return
		}
		if exit {
			_ = c.Close(websocket.StatusNormalClosure, "")
			return
		}
	}
}

// shell is a tiny line-editing shell: enough commands for a terminal test to
// see typed input echoed, a command's output, and the size the client set.
// Client frames are read from a byte stream the way termproxy reads them, so
// a frame may span messages and a message may hold several frames.
type shell struct {
	host       string
	line       []byte
	rows, cols int
	pending    []byte
	remaining  int
}

func (sh *shell) prompt() []byte { return []byte("root@" + sh.host + ":~# ") }

func (sh *shell) send(ctx context.Context, c *websocket.Conn, b []byte) error {
	return c.Write(ctx, websocket.MessageBinary, b)
}

// authenticate reads the `<user>:<ticket>\n` line; like termproxy, it waits
// for the newline, and any bytes after it are the first frames.
func (sh *shell) authenticate(ctx context.Context, c *websocket.Conn) bool {
	var buf []byte
	for len(buf) < 4096 {
		_, msg, err := c.Read(ctx)
		if err != nil {
			return false
		}
		buf = append(buf, msg...)
		if line, rest, ok := bytes.Cut(buf, []byte("\n")); ok {
			sh.pending = rest
			return string(line) == "root@pam:"+TermTicket
		}
	}
	return false
}

// feed applies the client's bytes: `0:<len>:<data>` input of exactly len
// bytes, `1:<cols>:<rows>:` resize, or `2` keepalive. It returns the output,
// whether the shell exited, and false on a frame termproxy would not accept.
func (sh *shell) feed(msg []byte) ([]byte, bool, bool) {
	sh.pending = append(sh.pending, msg...)
	var out []byte
	for {
		if sh.remaining > 0 {
			n := min(sh.remaining, len(sh.pending))
			if n == 0 {
				return out, false, true
			}
			o, exit := sh.input(sh.pending[:n])
			out = append(out, o...)
			sh.pending, sh.remaining = sh.pending[n:], sh.remaining-n
			if exit {
				return out, true, true
			}
			continue
		}
		if len(sh.pending) == 0 {
			return out, false, true
		}
		switch sh.pending[0] {
		case '2':
			sh.pending = sh.pending[1:]
		case '0':
			nums, rest, complete, ok := numbers(sh.pending, 1)
			if !ok {
				return out, false, false
			}
			if !complete {
				return out, false, true
			}
			sh.remaining, sh.pending = nums[0], rest
		case '1':
			nums, rest, complete, ok := numbers(sh.pending, 2)
			if !ok {
				return out, false, false
			}
			if !complete {
				return out, false, true
			}
			if nums[0] > 0 && nums[1] > 0 {
				sh.cols, sh.rows = nums[0], nums[1]
			}
			sh.pending = rest
		default:
			return out, false, false
		}
	}
}

// numbers parses `<type>:<n1>:...:<nk>:` from the head of b. complete is false
// while the frame header has not fully arrived.
func numbers(b []byte, k int) (nums []int, rest []byte, complete, ok bool) {
	if len(b) < 2 {
		return nil, nil, false, true
	}
	if b[1] != ':' {
		return nil, nil, false, false
	}
	rest = b[2:]
	for range k {
		field, after, found := bytes.Cut(rest, []byte(":"))
		if !found {
			return nil, nil, false, len(rest) < 12
		}
		n, err := strconv.Atoi(string(field))
		if err != nil || n < 0 {
			return nil, nil, false, false
		}
		nums, rest = append(nums, n), after
	}
	return nums, rest, true, true
}

func (sh *shell) input(data []byte) ([]byte, bool) {
	var out bytes.Buffer
	for _, b := range data {
		switch {
		case b == '\r' || b == '\n':
			out.WriteString("\r\n")
			reply, exit := sh.run(strings.TrimSpace(string(sh.line)))
			sh.line = sh.line[:0]
			if exit {
				out.WriteString("logout\r\n")
				return out.Bytes(), true
			}
			out.WriteString(reply)
			out.Write(sh.prompt())
		case b == 0x7f || b == 0x08:
			if len(sh.line) > 0 {
				sh.line = sh.line[:len(sh.line)-1]
				out.WriteString("\b \b")
			}
		case b == 0x03:
			sh.line = sh.line[:0]
			out.WriteString("^C\r\n")
			out.Write(sh.prompt())
		case b >= 0x20:
			sh.line = append(sh.line, b)
			out.WriteByte(b)
		}
	}
	return out.Bytes(), false
}

func (sh *shell) run(cmd string) (string, bool) {
	name, arg, _ := strings.Cut(cmd, " ")
	switch {
	case cmd == "":
		return "", false
	case cmd == "exit":
		return "", true
	case cmd == "hostname":
		return sh.host + "\r\n", false
	case cmd == "pveversion":
		return "pve-manager/8.1.0/fake (running kernel: 6.8.12-fake)\r\n", false
	case cmd == "stty size":
		return fmt.Sprintf("%d %d\r\n", sh.rows, sh.cols), false
	case name == "echo":
		return arg + "\r\n", false
	}
	return "-bash: " + name + ": command not found\r\n", false
}
