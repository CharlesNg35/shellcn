package dockerengine

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

// lineChanges counts the lines an edit added and removed, as a multiset of
// lines: enough for an audit to tell a one-line tweak from a rewrite without
// recording content, which may hold secrets.
func lineChanges(before, after string) (added, removed int) {
	seen := map[string]int{}
	for _, l := range strings.Split(before, "\n") {
		seen[l]++
	}
	for _, l := range strings.Split(after, "\n") {
		if seen[l] > 0 {
			seen[l]--
			continue
		}
		added++
	}
	for _, n := range seen {
		removed += n
	}
	return added, removed
}

// cutBeforeMarker takes the apply script's report of the replaced file's hash
// out of its output.
func cutBeforeMarker(stdout string) (rest, sha string) {
	var kept []string
	for _, l := range strings.Split(stdout, "\n") {
		if v, ok := strings.CutPrefix(l, composeBeforeMarker); ok {
			sha = strings.TrimSpace(v)
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "\n"), sha
}

var composeWarningMsg = regexp.MustCompile(`level=warning msg="((?:[^"\\]|\\.)*)"`)

// composeWarnings lists what `docker compose config` warned about, such as a
// variable that is not set and interpolates as blank.
func composeWarnings(stderr string) []string {
	out := []string{}
	for _, m := range composeWarningMsg.FindAllStringSubmatch(stderr, -1) {
		msg, err := strconv.Unquote(`"` + m[1] + `"`)
		if err != nil {
			msg = m[1]
		}
		out = append(out, strings.ReplaceAll(msg, composeCandidate, "the edited file"))
	}
	return out
}

// refuseRemoteSources keeps a review from fetching anything: `docker compose
// config` follows include and extends entries to git and OCI sources, and has
// no offline mode. A path with a variable is refused too, as it could resolve
// to one.
func refuseRemoteSources(content string) error {
	var doc map[string]any
	if yaml.Unmarshal([]byte(content), &doc) != nil {
		return nil
	}
	for _, src := range composeFileSources(doc) {
		if remoteSource(src) {
			return plugin.Explain(plugin.ErrInvalidInput, "The editor does not deploy remote or variable include and extends sources (%s); use a local file in the project directory.", src)
		}
	}
	return nil
}

func composeFileSources(doc map[string]any) []string {
	var out []string
	add := func(v any) {
		switch t := v.(type) {
		case string:
			out = append(out, t)
		case []any:
			for _, p := range t {
				if s, ok := p.(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	if includes, ok := doc["include"].([]any); ok {
		for _, inc := range includes {
			if m, ok := inc.(map[string]any); ok {
				add(m["path"])
				continue
			}
			add(inc)
		}
	}
	if services, ok := doc["services"].(map[string]any); ok {
		for _, svc := range services {
			if m, ok := svc.(map[string]any); ok {
				if ext, ok := m["extends"].(map[string]any); ok {
					add(ext["file"])
				}
			}
		}
	}
	return out
}

func remoteSource(src string) bool {
	s := strings.TrimSpace(src)
	return strings.Contains(s, "://") || strings.HasPrefix(s, "git@") || strings.Contains(s, "$") || strings.HasPrefix(s, "github.com/")
}
