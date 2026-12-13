package redis

import (
	"fmt"
	"regexp"
	"strings"
)

// The console never shows a secret the gateway keeps from its users: server
// passwords in CONFIG GET and password hashes in ACL GETUSER and ACL LIST are
// redacted, also when they come back inside an EXEC reply or from a command
// the console cannot identify.
const redactedValue = "(redacted)"

// multiQueue follows a console's MULTI block, so each element of the EXEC
// reply is redacted as the command it answers.
type multiQueue struct {
	open   bool
	queued [][]string
}

// after redacts a successful reply and follows MULTI, queued commands and
// EXEC. A nil queue still redacts.
func (q *multiQueue) after(t *commandTable, args []string, value any) any {
	if q == nil {
		return redactReply(t, args, value)
	}
	switch t.canonical(args[0]) {
	case "MULTI":
		q.open, q.queued = true, nil
		return value
	case "DISCARD":
		q.open, q.queued = false, nil
		return value
	case "EXEC":
		queued := q.queued
		q.open, q.queued = false, nil
		items, ok := value.([]any)
		if !ok {
			return redactUnknown(value)
		}
		out := make([]any, len(items))
		for i, item := range items {
			if i < len(queued) {
				out[i] = redactReply(t, queued[i], item)
			} else {
				out[i] = redactUnknown(item)
			}
		}
		return out
	}
	if q.open && value == "QUEUED" {
		q.queued = append(q.queued, args)
		return value
	}
	return redactReply(t, args, value)
}

// failed ends the block when EXEC or DISCARD fails (EXECABORT, no MULTI).
func (q *multiQueue) failed(t *commandTable, args []string) {
	if q == nil {
		return
	}
	if root := t.canonical(args[0]); root == "EXEC" || root == "DISCARD" {
		q.open, q.queued = false, nil
	}
}

// redactReply redacts what args answered; a command the console cannot
// identify (renamed past COMMAND) is redacted as if it could be any of them.
func redactReply(t *commandTable, args []string, value any) any {
	sub := ""
	if len(args) > 1 {
		sub = strings.ToUpper(args[1])
	}
	switch root := t.canonical(args[0]); {
	case root == "CONFIG" && sub == "GET":
		return redactPairs(value, secretConfig)
	case root == "ACL" && sub == "GETUSER":
		return redactPairs(value, func(k string) bool { return k == "passwords" })
	case root == "ACL" && sub == "LIST":
		return redactACLLines(value)
	case !t.resolved(args):
		return redactUnknown(value)
	}
	return value
}

func secretConfig(name string) bool {
	return strings.Contains(name, "pass") || name == "masterauth"
}

// redactPairs replaces the value of every key secret names, in a RESP3 map
// or a flat key/value array.
func redactPairs(value any, secret func(string) bool) any {
	key := func(k any) bool { return secret(strings.ToLower(fmt.Sprint(k))) }
	switch v := value.(type) {
	case []any:
		out := append([]any(nil), v...)
		for i := 0; i+1 < len(out); i += 2 {
			if key(out[i]) {
				out[i+1] = redactedLeaf(out[i+1])
			}
		}
		return out
	case map[any]any:
		out := make(map[any]any, len(v))
		for k, item := range v {
			if key(k) {
				item = redactedLeaf(item)
			}
			out[k] = item
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			if key(k) {
				item = redactedLeaf(item)
			}
			out[k] = item
		}
		return out
	}
	return value
}

// redactedLeaf keeps an empty value visible as empty (no password set) and
// redacts each element of a list of hashes.
func redactedLeaf(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if x == "" {
			return x
		}
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = redactedValue
		}
		return out
	}
	return redactedValue
}

// aclSecret is a password hash (#…) or clear password (>…) in an ACL rule.
var aclSecret = regexp.MustCompile(`(^|\s)([#>])\S+`)

func redactACLLines(value any) any {
	switch v := value.(type) {
	case string:
		return aclSecret.ReplaceAllString(v, "${1}${2}"+redactedValue)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = redactACLLines(item)
		}
		return out
	}
	return value
}

// redactUnknown fails closed on a reply whose command is unknown: any secret
// key, password list or ACL rule anywhere in it is redacted.
func redactUnknown(value any) any {
	secret := func(k string) bool { return secretConfig(k) || k == "passwords" }
	switch v := value.(type) {
	case string:
		if strings.HasPrefix(v, "user ") {
			return redactACLLines(v)
		}
		return v
	case []any:
		out := redactPairs(v, secret).([]any)
		for i, item := range out {
			out[i] = redactUnknown(item)
		}
		return out
	case map[any]any:
		out := redactPairs(v, secret).(map[any]any)
		for k, item := range out {
			out[k] = redactUnknown(item)
		}
		return out
	case map[string]any:
		out := redactPairs(v, secret).(map[string]any)
		for k, item := range out {
			out[k] = redactUnknown(item)
		}
		return out
	}
	return value
}
