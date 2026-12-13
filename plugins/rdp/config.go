package rdp

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	fieldKeyboard     = "keyboard_layout"
	keyboardUS        = "en-us"
	keyboardUnicode   = "unicode"
	fieldStartProgram = "start_program"
	fieldStartFolder  = "start_folder"
)

const (
	defaultPort   = 3389
	defaultWidth  = 1280
	defaultHeight = 800
)

// CredentialRDPPassword is the plugin-owned reusable credential kind: an RDP
// username (identity) plus password (secret).
const CredentialRDPPassword plugin.CredentialKind = "rdp_password"

func credentialKinds() []plugin.CredentialKindInfo {
	return []plugin.CredentialKindInfo{
		{
			Kind: CredentialRDPPassword, Label: "RDP password",
			Fields: []plugin.Field{
				plugin.CredentialPublicField(plugin.Field{Key: "username", Label: "Username", Type: plugin.FieldText, Required: true}),
				plugin.CredentialSecretField(plugin.Field{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true}),
			},
		},
	}
}

// RDP carries the start program and folder in 512-byte UTF-16 fields.
var startPathLimit = []plugin.Validator{{Type: plugin.ValidatorMax, Value: 255, Message: "At most 255 characters."}}

func configSchema(protocol string) plugin.Schema {
	hostValidators := []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[^ \t\r\n\f\v/]+$`, Message: "Enter a host name or IP address, not a URL."}}
	return plugin.Schema{Groups: []plugin.Group{
		{Name: "Basic", Fields: []plugin.Field{
			{Key: "host", Label: "Host name or IP", Type: plugin.FieldText, Required: true, Placeholder: "10.0.0.1", Validators: hostValidators},
			{Key: "port", Label: "Port", Type: plugin.FieldNumber, Default: defaultPort, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
			{Key: "domain", Label: "Domain", Type: plugin.FieldText, Placeholder: "WORKGROUP"},
		}},
		{Name: "Auth", Fields: []plugin.Field{
			{Key: "auth", Label: "Authentication", Type: plugin.FieldSelect, Required: true, Default: "password", Options: []plugin.Option{
				{Label: "Password", Value: "password"},
				{Label: "Stored password", Value: "credential"},
			}},
			{Key: "username", Label: "Username", Type: plugin.FieldText, Required: true, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "password"}}}},
			{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true, Secret: true, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "password"}}}},
			{Key: "credential_id", Label: "Stored password", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: CredentialRDPPassword, Protocols: []string{protocol},
			}, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "credential"}}}},
		}},
		{Name: "Security", Fields: []plugin.Field{
			{Key: fieldTLSMode, Label: "Server certificate", Type: plugin.FieldSelect, Required: true, Default: tlsModePinned, Options: []plugin.Option{
				{Label: "Pin fingerprint (trust on first use)", Value: tlsModePinned},
				{Label: "Verify with system certificate authorities", Value: tlsModeCA},
				{Label: "Do not verify (unsafe)", Value: tlsModeInsecure},
			}, Help: "Pinning shows the certificate fingerprint on first connect and asks you to trust it; later connections fail if it changes. Without verification anyone on the network path can intercept the password."},
			{Key: fieldTLSFingerprint, Label: "Pinned certificate fingerprint", Type: plugin.FieldText, Pin: true, Placeholder: "SHA256:AB:CD:...", Help: "Leave empty to review and trust the fingerprint on first connect.", VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: fieldTLSMode, Op: plugin.OpEq, Value: tlsModePinned}}}},
		}},
		{Name: "Display", Fields: []plugin.Field{
			{Key: "resolution", Label: "Desktop size", Type: plugin.FieldSelect, Default: "1280x800", Help: "Remote desktop size at connect. Choose Match panel size in the desktop's Display settings to follow the panel instead.", Options: []plugin.Option{
				{Label: "1280 x 800", Value: "1280x800"},
				{Label: "1600 x 900", Value: "1600x900"},
				{Label: "1920 x 1080", Value: "1920x1080"},
				{Label: "2560 x 1440", Value: "2560x1440"},
				{Label: "3840 x 2160", Value: "3840x2160"},
				{Label: "1366 x 768", Value: "1366x768"},
				{Label: "1024 x 768", Value: "1024x768"},
			}},
			{Key: fieldSpeed, Label: "Connection speed", Type: plugin.FieldSelect, Default: speedBroadband, Options: speedOptions(), Help: "Desktop effects the server leaves out to save bandwidth: wallpaper on broadband; also themes, animations and window contents while dragging on a slow link."},
			{Key: "view_only", Label: "View only", Type: plugin.FieldToggle, Default: false, Help: "The gateway drops keyboard, mouse, clipboard and resize input, so nobody can act on this desktop through ShellCN."},
		}},
		{Name: "Session", Fields: []plugin.Field{
			{Key: fieldKeyboard, Label: "Remote keyboard layout", Type: plugin.FieldSelect, Default: keyboardUS, Options: keyboardOptions(), Help: "The layout the remote session uses for your keys; pick the one your own keyboard has. On any layout but English (US), text sent with Type it and input from an IME or a phone keyboard is typed as Unicode, which some servers (FreeRDP, xrdp) drop for characters they cannot map."},
			{Key: fieldStartProgram, Label: "Start program", Type: plugin.FieldText, Placeholder: "C:\\Windows\\System32\\notepad.exe", Validators: startPathLimit, Help: "Runs this program instead of the desktop shell when the session starts, at most 255 characters with its arguments. The server must allow it (Windows: the \"Start a program on connection\" policy)."},
			{Key: fieldStartFolder, Label: "Start in folder", Type: plugin.FieldText, Validators: startPathLimit, Placeholder: "C:\\Users\\Public", VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: fieldStartProgram, Op: plugin.OpNotEmpty}}}},
		}},
	}}
}

type connectOptions struct {
	Host     string
	Port     int
	User     string
	Domain   string
	Password string
	Width    int
	Height   int
	TLS      tlsPolicy
	ViewOnly bool
	Unicode  bool
	Keyboard uint32
	Perf     uint32
	Program  string
	Folder   string
}

// parseResolution turns "1920x1080" into width/height, falling back to the
// default for an empty or malformed value.
func parseResolution(s string) (int, int) {
	parts := strings.SplitN(strings.ToLower(strings.TrimSpace(s)), "x", 2)
	if len(parts) != 2 {
		return defaultWidth, defaultHeight
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w < 640 || h < 480 || w > 8192 || h > 8192 {
		return defaultWidth, defaultHeight
	}
	return w, h
}

func parseConnectOptions(cfg plugin.ConnectConfig) (connectOptions, error) {
	port, ok := cfg.Int("port")
	if !ok || port == 0 {
		port = defaultPort
	}
	auth := strings.TrimSpace(cfg.String("auth"))
	if auth == "" {
		auth = "password"
	}
	switch auth {
	case "password", "credential":
	default:
		return connectOptions{}, fmt.Errorf("%w: unsupported authentication method", plugin.ErrInvalidInput)
	}
	w, h := parseResolution(cfg.String("resolution"))
	policy, err := parseTLSPolicy(cfg.String(fieldTLSMode), strings.TrimSpace(cfg.String(fieldTLSFingerprint)))
	if err != nil {
		return connectOptions{}, err
	}
	opts := connectOptions{
		Host:     strings.TrimSpace(cfg.String("host")),
		Port:     port,
		User:     strings.TrimSpace(cfg.String("username")),
		Domain:   strings.TrimSpace(cfg.String("domain")),
		Password: cfg.String("password"),
		Width:    w,
		Height:   h,
		TLS:      policy,
		ViewOnly: cfg.Bool("view_only"),
		Perf:     performanceFlags(cfg.String(fieldSpeed)),
		Program:  strings.TrimSpace(cfg.String(fieldStartProgram)),
		Folder:   strings.TrimSpace(cfg.String(fieldStartFolder)),
	}
	opts.Keyboard, opts.Unicode = lookupKeyboard(cfg.String(fieldKeyboard))
	if auth == "credential" {
		if secret := cfg.CredentialValueFor(plugin.CredentialRefField, "password"); secret != "" {
			opts.Password = secret
		}
		if identity := cfg.CredentialValueFor(plugin.CredentialRefField, "username"); identity != "" {
			opts.User = identity
		}
	}
	if opts.Host == "" {
		return connectOptions{}, fmt.Errorf("%w: host is required", plugin.ErrInvalidInput)
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return connectOptions{}, fmt.Errorf("%w: port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	if strings.ContainsAny(opts.Host, " \t\r\n/") {
		return connectOptions{}, fmt.Errorf("%w: host must be a host name or IP address, not a URL", plugin.ErrInvalidInput)
	}
	if opts.User == "" {
		return connectOptions{}, fmt.Errorf("%w: username is required", plugin.ErrInvalidInput)
	}
	if strings.TrimSpace(opts.Password) == "" {
		return connectOptions{}, fmt.Errorf("%w: password is required for the selected authentication method", plugin.ErrInvalidInput)
	}
	return opts, nil
}

func connect(cfg plugin.ConnectConfig) (plugin.Session, error) {
	opts, err := parseConnectOptions(cfg)
	if err != nil {
		return nil, err
	}
	var dial dialer
	if cfg.Net != nil {
		dial = cfg.Net.DialContext
	}
	return &Session{opts: rdpOptions{
		addr:        net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)),
		domain:      opts.Domain,
		user:        opts.User,
		password:    opts.Password,
		width:       opts.Width,
		height:      opts.Height,
		tls:         opts.TLS,
		dial:        dial,
		viewOnly:    opts.ViewOnly,
		unicodeText: opts.Unicode,
		keyboard:    opts.Keyboard,
		perf:        opts.Perf,
		program:     opts.Program,
		folder:      opts.Folder,
	}}, nil
}
