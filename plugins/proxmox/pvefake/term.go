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

func (s *Server) termProxy(w http.ResponseWriter, r *http.Request) {
	if _, err := termHost(r); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	Write(w, map[string]any{"port": "5900", "ticket": TermTicket, "user": "root@pam", "upid": UPID})
}

func (s *Server) termSocket(w http.ResponseWriter, r *http.Request) {
	host, err := termHost(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if r.URL.Query().Get("vncticket") != TermTicket {
		http.Error(w, "invalid vncticket", http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	ctx := r.Context()
	_, auth, err := c.Read(ctx)
	if err != nil || strings.TrimSpace(string(auth)) != "root@pam:"+TermTicket {
		_ = c.Close(websocket.StatusPolicyViolation, "authentication failed")
		return
	}
	sh := &shell{host: host, rows: 24, cols: 80}
	if c.Write(ctx, websocket.MessageBinary, []byte("OK")) != nil || sh.send(ctx, c, sh.prompt()) != nil {
		return
	}
	for {
		_, msg, err := c.Read(ctx)
		if err != nil {
			return
		}
		out, exit := sh.frame(msg)
		if len(out) > 0 && sh.send(ctx, c, out) != nil {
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
type shell struct {
	host       string
	line       []byte
	rows, cols int
}

func (sh *shell) prompt() []byte { return []byte("root@" + sh.host + ":~# ") }

func (sh *shell) send(ctx context.Context, c *websocket.Conn, b []byte) error {
	return c.Write(ctx, websocket.MessageBinary, b)
}

// frame applies one client frame: `0:<len>:<data>` input, `1:<rows>:<cols>:`
// resize, or `2` keepalive. It returns the output and whether the shell exited.
func (sh *shell) frame(msg []byte) ([]byte, bool) {
	kind, rest, _ := bytes.Cut(msg, []byte(":"))
	switch string(kind) {
	case "0":
		_, data, ok := bytes.Cut(rest, []byte(":"))
		if !ok {
			return nil, false
		}
		return sh.input(data)
	case "1":
		parts := strings.Split(string(rest), ":")
		if len(parts) >= 2 {
			rows, errR := strconv.Atoi(parts[0])
			cols, errC := strconv.Atoi(parts[1])
			if errR == nil && errC == nil && rows > 0 && cols > 0 {
				sh.rows, sh.cols = rows, cols
			}
		}
	}
	return nil, false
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
