package dockerengine

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/distribution/reference"
	dockerclient "github.com/moby/moby/client"
	"golang.org/x/text/unicode/norm"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// RegistryLoginsField is the connection setting that holds the registry
// logins the engine signs in with when it pulls or pushes.
const RegistryLoginsField = "registry_logins"

// RegistryPushField is the connection setting that lets a push sign in with
// a stored registry login when no username is typed for it.
const RegistryPushField = "registry_push"

const dockerHub = "docker.io"

const pushSetting = "Allow pushes with stored registry logins"

type registryLogin struct {
	registry, username, password string
}

// ConfigSchema is the connection form of an engine plugin.
func ConfigSchema() plugin.Schema {
	return plugin.Schema{Groups: []plugin.Group{{Name: "Registries", Fields: []plugin.Field{{
		Key: RegistryLoginsField, Label: "Registry logins", Type: plugin.FieldCredentialRef,
		Credential: &plugin.CredentialSelector{Kind: plugin.CredentialKindContainerRegistry, Multiple: true},
		Help:       "Pulls sign in to a registry with its login. Images from other registries are pulled anonymously.",
	}, {
		Key: RegistryPushField, Label: pushSetting, Type: plugin.FieldToggle, Default: false,
		Help: "Anyone with images.write on this connection can then push images as the stored login for the image's registry. Off, a push signs in only with a username and password typed for it.",
	}}}}}
}

// registryLogins reads the logins a connection carries, the first one winning
// for a registry listed twice.
func registryLogins(cfg plugin.ConnectConfig) []registryLogin {
	var out []registryLogin
	for _, cred := range cfg.CredentialsFor(RegistryLoginsField) {
		login := registryLogin{
			registry: normalizeRegistry(cred.Values["registry"]),
			username: strings.TrimSpace(cred.Values["username"]),
			password: cred.Values["password"],
		}
		if login.registry == "" || slices.ContainsFunc(out, func(l registryLogin) bool { return l.registry == login.registry }) {
			continue
		}
		out = append(out, login)
	}
	return out
}

// registryHost is a host name or bracketed IP with an optional port.
var registryHost = regexp.MustCompile(`^(\[[0-9a-f:.]+\]|[a-z0-9]([a-z0-9.-]*[a-z0-9])?)(:[0-9]{1,5})?$`)

// normalizeRegistry reduces what a user may type for a registry (a URL, a
// Docker Hub alias) to the host the image references name, or "" when it
// names no single host. Userinfo typed into it is dropped, so a password
// there is never listed or sent, and nothing after the authority can move
// the login to another host.
func normalizeRegistry(raw string) string {
	host := strings.ToLower(strings.TrimSpace(norm.NFKC.String(raw)))
	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}
	if i := strings.IndexAny(host, "/?#\\"); i >= 0 {
		host = host[:i]
	}
	if strings.Count(host, "@") > 1 {
		return ""
	}
	if _, after, ok := strings.Cut(host, "@"); ok {
		host = after
	}
	if !registryHost.MatchString(host) {
		return ""
	}
	switch host {
	case "index.docker.io", "registry-1.docker.io", "hub.docker.com":
		return dockerHub
	}
	return host
}

// registryOf is the registry host an image reference pulls from.
func registryOf(ref string) string {
	named, err := reference.ParseNormalizedNamed(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	return reference.Domain(named)
}

func (s *Session) loginFor(ref string) (registryLogin, bool) {
	host := registryOf(ref)
	for _, login := range s.logins {
		if login.registry == host {
			return login, true
		}
	}
	return registryLogin{}, false
}

// registryAuth is the X-Registry-Auth value for ref, or "" to go anonymous.
func (s *Session) registryAuth(ref string) (string, error) {
	login, ok := s.loginFor(ref)
	if !ok {
		return "", nil
	}
	return encodeRegistryAuth(login.username, login.password)
}

// pushAuth is the X-Registry-Auth for a push: the typed login, else the
// stored one when the connection allows pushes with stored logins.
func (s *Session) pushAuth(ref, username, password string) (string, error) {
	auth, err := encodeRegistryAuth(username, password)
	if err != nil || auth != "" || !s.pushLogins {
		return auth, err
	}
	return s.registryAuth(ref)
}

// pushErr points a refused push that had no typed login at the setting that
// lets it use the stored one.
func (s *Session) pushErr(ref string, typed bool, err error) error {
	if err == nil {
		return nil
	}
	if typed || s.pushLogins || !refusedPull(err.Error()) {
		return DockerErr(err)
	}
	if _, ok := s.loginFor(ref); !ok {
		return DockerErr(err)
	}
	return fmt.Errorf("%w: %w. A login for %s is stored but not used for pushes: type a username and password, or turn on %q in this connection's settings", plugin.ErrInvalidInput, err, cmp.Or(registryOf(ref), dockerHub), pushSetting)
}

func (s *Session) pullOptions(ref string) (dockerclient.ImagePullOptions, error) {
	auth, err := s.registryAuth(ref)
	return dockerclient.ImagePullOptions{RegistryAuth: auth}, err
}

// pullErr explains a refused pull: a registry with no login gets a pointer
// to the setting that adds one.
func (s *Session) pullErr(ref string, err error) error {
	if err == nil {
		return nil
	}
	if !cerrdefs.IsUnauthorized(err) && !cerrdefs.IsPermissionDenied(err) && !cerrdefs.IsNotFound(err) && !refusedPull(err.Error()) {
		return DockerErr(err)
	}
	hint := s.loginHint(ref)
	if hint == "" {
		return DockerErr(err)
	}
	sentinel := plugin.ErrInvalidInput
	if cerrdefs.IsNotFound(err) {
		sentinel = plugin.ErrNotFound
	}
	return fmt.Errorf("%w: %w. %s", sentinel, err, hint)
}

// pullMessage adds the same pointer to a refusal a pull reports mid-stream.
func (s *Session) pullMessage(ref, msg string) string {
	if !refusedPull(msg) {
		return msg
	}
	if hint := s.loginHint(ref); hint != "" {
		return msg + ". " + hint
	}
	return msg
}

// refusedPull recognises a registry turning an anonymous or wrong login away;
// registries word it differently, and the daemon passes their text on.
func refusedPull(msg string) bool {
	lower := strings.ToLower(msg)
	for _, sign := range []string{"denied", "unauthorized", "authentication required", "no basic auth credentials", "docker login"} {
		if strings.Contains(lower, sign) {
			return true
		}
	}
	return false
}

func (s *Session) loginHint(ref string) string {
	if _, ok := s.loginFor(ref); ok {
		return ""
	}
	return "If the image is private, add a login for " + cmp.Or(registryOf(ref), dockerHub) + " under Registry logins in this connection's settings."
}

// ListRegistries lists the registry logins of the connection, without secrets.
func ListRegistries(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	rows := make([]Row, 0, len(s.logins))
	for _, login := range s.logins {
		rows = append(rows, Row{"registry": login.registry, "username": login.username})
	}
	return plugin.Page[Row]{Items: rows, Total: ptr(len(rows))}, nil
}

// CheckRegistry signs the daemon in to one registry with its stored login, to
// prove the login works before a pull needs it.
func CheckRegistry(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	host := normalizeRegistry(rc.Param("id"))
	i := slices.IndexFunc(s.logins, func(l registryLogin) bool { return l.registry == host })
	if i < 0 {
		return nil, fmt.Errorf("%w: no login for registry %q", plugin.ErrNotFound, host)
	}
	login := s.logins[i]
	server := login.registry
	if server == dockerHub {
		server = ""
	}
	_, err = s.cli.RegistryLogin(rc.Ctx, dockerclient.RegistryLoginOptions{
		Username: login.username, Password: login.password, ServerAddress: server,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %s refused the login for %s: %w", plugin.ErrInvalidInput, login.registry, login.username, DockerErr(err))
	}
	return ActionResult{OK: true}, nil
}
