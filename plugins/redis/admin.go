package redis

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	slowlogEntries   = 128
	slowlogArgsLimit = 512
)

func adminRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "redis.slowlog.list", Method: plugin.MethodGet, Path: "/slowlog", Permission: "redis.slowlog.read", Risk: plugin.RiskSafe, AuditEvent: "redis.slowlog.list", Handle: listSlowlog},
		{ID: "redis.client.kill", Method: plugin.MethodPost, Path: "/clients/{id}/kill", Permission: "redis.clients.kill", Risk: plugin.RiskPrivileged, AuditEvent: "redis.client.kill", Handle: killClient},
		{ID: "redis.memory.keys", Method: plugin.MethodGet, Path: "/memory/keys", Permission: "redis.memory.read", Risk: plugin.RiskSafe, AuditEvent: "redis.memory.keys", Timeout: memoryScanTimeout + memoryRouteSlack, Handle: listBigKeys},
		{ID: "redis.memory.prefixes", Method: plugin.MethodGet, Path: "/memory/prefixes", Permission: "redis.memory.read", Risk: plugin.RiskSafe, AuditEvent: "redis.memory.prefixes", Timeout: memoryScanTimeout + memoryRouteSlack, Handle: listMemoryPrefixes},
	}
}

func listSlowlog(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	entries, err := s.client.SlowLogGet(ctx, slowlogEntries).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	rows := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, map[string]any{
			"_id":      strconv.FormatInt(e.ID, 10),
			"id":       e.ID,
			"time":     e.Time.UTC(),
			"duration": e.Duration.Microseconds(),
			"command":  slowlogCommand(e.Args),
			"client":   e.ClientAddr,
			"name":     e.ClientName,
		})
	}
	return plugin.PageRows(rc, rows)
}

// slowlogCommand joins a logged command for display; Redis already shortens
// long arguments, and binary bytes are escaped so the row stays readable.
func slowlogCommand(args []string) string {
	var b strings.Builder
	for i, arg := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if !utf8.ValidString(arg) {
			arg = escapeBinary(arg)
		}
		if strings.ContainsAny(arg, " \t\"") {
			arg = strconv.Quote(arg)
		}
		b.WriteString(arg)
		if b.Len() > slowlogArgsLimit {
			return b.String()[:slowlogArgsLimit] + "…"
		}
	}
	return b.String()
}

// killClient closes one client connection by its CLIENT LIST id.
func killClient(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(strings.TrimSpace(rc.Param("id")), 10, 64)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("%w: client id must be a positive number", plugin.ErrInvalidInput)
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	killed, err := s.client.ClientKillByFilter(ctx, "ID", strconv.FormatInt(id, 10)).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	if killed == 0 {
		return nil, fmt.Errorf("%w: client %d is no longer connected", plugin.ErrNotFound, id)
	}
	return actionResult{OK: true}, nil
}

func clientActions() []plugin.Action {
	return []plugin.Action{{
		ID: "redis.client.kill", Label: "Kill connection", Icon: plugin.Lucide("unplug"), RouteID: "redis.client.kill",
		Params: map[string]string{"id": "${record.id}"}, Target: "client ${record.id} (${record.addr})", ConfirmPhrase: "${record.id}",
		Confirm: true, ConfirmText: "Their blocking calls and subscriptions end, and clients that reconnect come back with a new id.",
		ConfirmTextOne: "Its blocking calls and subscriptions end, and a client that reconnects comes back with a new id.",
		Bulk:           true, Noun: &plugin.Noun{One: "client connection", Other: "client connections"}, Verb: "Close",
	}}
}
