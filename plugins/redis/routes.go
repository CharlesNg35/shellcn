package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/plugins/shared/natsort"
	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Key names and string values are binary-safe in Redis but JSON strings are not,
// so anything that is not valid UTF-8 travels base64 encoded and says so.
const base64Encoding = "base64"

type keyEntry struct {
	Key         string `json:"key"`
	KeyEncoding string `json:"keyEncoding,omitempty"`
	Label       string `json:"label,omitempty"`
	Type        string `json:"type,omitempty"`
	TTL         int64  `json:"ttl,omitempty"`
	Size        int64  `json:"size,omitempty"`
}

type keyDetail struct {
	Key           string `json:"key"`
	KeyEncoding   string `json:"keyEncoding,omitempty"`
	Label         string `json:"label,omitempty"`
	Type          string `json:"type,omitempty"`
	TTL           int64  `json:"ttl,omitempty"`
	Size          int64  `json:"size,omitempty"`
	Encoding      string `json:"encoding,omitempty"`
	Value         any    `json:"value,omitempty"`
	ValueEncoding string `json:"valueEncoding,omitempty"`
	Truncated     bool   `json:"truncated,omitempty"`
	ReadOnly      string `json:"readOnly,omitempty"`
}

var (
	stringReadLimit int64 = 1 << 20
	// beforeWriteCommit lets tests change a key between the read and the commit.
	beforeWriteCommit func()
	// expireTimeCommand reads a key's absolute expiry; tests rename it to play
	// a server older than Redis 7.
	expireTimeCommand = "PEXPIRETIME"
)

type actionResult struct {
	OK bool `json:"ok"`
}

type databaseOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Keys  int64  `json:"keys,omitempty"`
}

type scopedRedis struct {
	session  *Session
	client   *redisclient.Client
	database int
	owned    bool
}

// monitorConn is a dedicated connection for the MONITOR stream. go-redis returns
// a pooled connection to its pool right after issuing MONITOR; the pool then
// reaps it for carrying "unread data" (the monitor feed), which silently stalls
// the stream. A sticky single connection with no read timeout keeps it alive.
//
// Teardown closes the captured raw socket directly: the pool's own close runs a
// health-check read that deadlocks against the live, timeout-free reader.
type monitorConn struct {
	client *redisclient.Client
	conn   *redisclient.Conn

	mu   sync.Mutex
	raws []net.Conn
}

type confirmationError struct {
	message string
}

func (e confirmationError) Error() string { return e.message }

const databaseScopeParam = "database"

const (
	// maxKeysPerPage is the hard ceiling on the per-page key target, independent of
	// the configured scan count or a client-supplied limit. Because whole SCAN
	// batches are consumed (see scanKeyPage), a page may return up to one batch
	// beyond this, never an unbounded slice of the keyspace.
	maxKeysPerPage = plugin.MaxPageLimit
	// maxScanBatchesPerPage bounds the SCAN round trips one page may issue. A
	// selective pattern over a large keyspace can otherwise walk the whole keyspace
	// inside a single request before it collects a full page; the returned cursor
	// lets the caller resume instead.
	maxScanBatchesPerPage = 10
)

// keyScanner performs one SCAN round trip. listKeys binds it to the scoped client;
// tests bind it to a fake keyspace.
type keyScanner func(ctx context.Context, cursor uint64, match string, count int64) ([]string, uint64, error)

func routes() []plugin.Route {
	out := append(baseRoutes(), keyOpRoutes()...)
	out = append(out, adminRoutes()...)
	return append(out, pubsubRoutes()...)
}

func baseRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "redis.overview", Method: plugin.MethodGet, Path: "/overview", Permission: "redis.read", Risk: plugin.RiskSafe, AuditEvent: "redis.overview", Handle: overview},
		{ID: "redis.info", Method: plugin.MethodGet, Path: "/info", Permission: "redis.read", Risk: plugin.RiskSafe, AuditEvent: "redis.info", Handle: infoRoute},
		{ID: "redis.databases.list", Method: plugin.MethodGet, Path: "/databases", Permission: "redis.read", Risk: plugin.RiskSafe, AuditEvent: "redis.databases.list", Handle: listDatabases},
		{ID: "redis.keys.list", Method: plugin.MethodGet, Path: "/keys", Permission: "redis.keys.read", Risk: plugin.RiskSafe, AuditEvent: "redis.keys.list", Handle: listKeys},
		{ID: "redis.key.read", Method: plugin.MethodGet, Path: "/keys/{key}", Permission: "redis.keys.read", Risk: plugin.RiskSafe, AuditEvent: "redis.key.read", Handle: readKey},
		{ID: "redis.key.write", Method: plugin.MethodPut, Path: "/keys/{key}", Permission: "redis.keys.write", Risk: plugin.RiskWrite, AuditEvent: "redis.key.write", Handle: writeKey},
		{ID: "redis.key.members", Method: plugin.MethodGet, Path: "/keys/{key}/members", Permission: "redis.keys.read", Risk: plugin.RiskSafe, AuditEvent: "redis.key.members", Handle: listMembers},
		{ID: "redis.key.member.write", Method: plugin.MethodPut, Path: "/keys/{key}/members", Permission: "redis.keys.write", Risk: plugin.RiskWrite, AuditEvent: "redis.key.member.write", Handle: writeMemberRoute},
		{ID: "redis.key.member.delete", Method: plugin.MethodPost, Path: "/keys/{key}/members/delete", Permission: "redis.keys.write", Risk: plugin.RiskDestructive, AuditEvent: "redis.key.member.delete", Handle: deleteMemberRoute},
		{ID: "redis.key.delete", Method: plugin.MethodDelete, Path: "/keys/{key}", Permission: "redis.keys.delete", Risk: plugin.RiskDestructive, AuditEvent: "redis.key.delete", Handle: deleteKey},
		{ID: "redis.clients.list", Method: plugin.MethodGet, Path: "/clients", Permission: "redis.clients.read", Risk: plugin.RiskSafe, AuditEvent: "redis.clients.list", Handle: listClients},
		{ID: "redis.channels.list", Method: plugin.MethodGet, Path: "/channels", Permission: "redis.pubsub.read", Risk: plugin.RiskSafe, AuditEvent: "redis.channels.list", Handle: listChannels},
		{ID: "redis.terminal", Method: plugin.MethodWS, Path: "/terminal", Permission: "redis.command.execute", Risk: plugin.RiskPrivileged, AuditEvent: "redis.terminal", Stream: terminalStream},
		{ID: "redis.monitor", Method: plugin.MethodWS, Path: "/monitor", Permission: "redis.monitor.read", Risk: plugin.RiskPrivileged, AuditEvent: "redis.monitor", Stream: monitorStream},
		{ID: "redis.completion", Method: plugin.MethodGet, Path: "/completion", Permission: "redis.read", Risk: plugin.RiskSafe, AuditEvent: "redis.completion", Handle: completionRoute},
	}
}

func redisSession(rc *plugin.RequestContext) (*Session, error) {
	s, err := unwrap(rc.Session)
	if err != nil {
		return nil, err
	}
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	return s, nil
}

func scopedRedisClient(rc *plugin.RequestContext) (*scopedRedis, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	db, err := selectedDatabase(rc, s.opts.Database)
	if err != nil {
		return nil, err
	}
	return scopedRedisForDB(s, db, false), nil
}

func scopedRedisForDB(s *Session, db int, dedicated bool) *scopedRedis {
	if dedicated {
		opts := *s.client.Options()
		opts.DB = db
		return &scopedRedis{session: s, client: redisclient.NewClient(&opts), database: db, owned: true}
	}
	return &scopedRedis{session: s, client: s.scopedClient(db), database: db}
}

func newMonitorConn(s *Session, db int) *monitorConn {
	opts := *s.client.Options()
	opts.DB = db
	opts.PoolSize = 1
	opts.MinIdleConns = 0
	opts.ReadTimeout = -1
	mc := &monitorConn{}
	dial := opts.Dialer
	opts.Dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		if err == nil {
			mc.mu.Lock()
			mc.raws = append(mc.raws, conn)
			mc.mu.Unlock()
		}
		return conn, err
	}
	mc.client = redisclient.NewClient(&opts)
	mc.conn = mc.client.Conn()
	return mc
}

func (m *monitorConn) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	raws := m.raws
	m.raws = nil
	m.mu.Unlock()
	for _, c := range raws {
		_ = c.Close()
	}
	// Skip conn.Close(): the sticky pool returns the connection to the parent pool
	// and inspects its buffered data, racing the monitor reader. Closing the raw
	// socket above already unblocks the reader; client.Close() drops the pool.
	if m.client != nil {
		_ = m.client.Close()
	}
}

func (sr *scopedRedis) Close() {
	if sr == nil || !sr.owned || sr.client == nil {
		return
	}
	_ = sr.client.Close()
}

func selectedDatabase(rc *plugin.RequestContext, fallback int) (int, error) {
	raw := strings.TrimSpace(rc.Param(databaseScopeParam))
	if raw == "" {
		return fallback, nil
	}
	db, err := strconv.Atoi(raw)
	if err != nil || db < 0 {
		return 0, fmt.Errorf("%w: database must be a non-negative number", plugin.ErrInvalidInput)
	}
	return db, nil
}

func overview(rc *plugin.RequestContext) (any, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	info, err := sr.client.Info(ctx, "server", "replication", "clients", "memory", "stats", "keyspace").Result()
	if err != nil {
		return nil, redisErr(err)
	}
	sections := parseInfo(info)
	db := "db" + strconv.Itoa(sr.database)
	out := map[string]any{
		"database": sr.database,
		"address":  sr.client.Options().Addr,
		"readOnly": sr.session.opts.ReadOnly,
	}
	for _, key := range overviewInfoKeys() {
		if v, ok := sections[key]; ok {
			out[key] = v
		}
	}
	for _, key := range overviewNumericKeys() {
		if n, err := strconv.ParseFloat(sections[key], 64); err == nil {
			out[key] = n
		}
	}
	keys := int64(0)
	if v, ok := sections[db]; ok {
		out["keyspace"] = v
		fields := parseInfoFields(v)
		keys, _ = strconv.ParseInt(fields["keys"], 10, 64)
		if expires, err := strconv.ParseInt(fields["expires"], 10, 64); err == nil {
			out["expires"] = expires
		}
	}
	out["keys"] = keys
	if ratio, ok := hitRatio(sections["keyspace_hits"], sections["keyspace_misses"]); ok {
		out["hit_ratio"] = ratio
	}
	return out, nil
}

// overviewNumericKeys are the INFO fields the overview shows typed (bytes,
// durations, counts), so they travel as numbers.
func overviewNumericKeys() []string {
	return []string{
		"uptime_in_seconds", "connected_clients", "blocked_clients", "instantaneous_ops_per_sec",
		"used_memory", "used_memory_peak", "maxmemory", "total_commands_processed",
		"keyspace_hits", "keyspace_misses", "evicted_keys", "expired_keys",
	}
}

// hitRatio is the share of key lookups that found their key, in percent.
func hitRatio(hits, misses string) (float64, bool) {
	h, errH := strconv.ParseFloat(hits, 64)
	m, errM := strconv.ParseFloat(misses, 64)
	if errH != nil || errM != nil || h+m == 0 {
		return 0, false
	}
	return math.Round(h*1000/(h+m)) / 10, true
}

func overviewInfoKeys() []string {
	return []string{
		"redis_version", "redis_mode", "role",
		"connected_clients", "blocked_clients", "tracking_clients",
		"used_memory_human", "used_memory_peak_human", "mem_fragmentation_ratio", "maxmemory_policy",
		"total_commands_processed", "instantaneous_ops_per_sec", "keyspace_hits", "keyspace_misses",
	}
}

func listDatabases(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	keyCounts := map[int]int64{}
	if info, err := s.client.Info(ctx, "keyspace").Result(); err == nil {
		for name, values := range parseInfo(info) {
			if !strings.HasPrefix(name, "db") {
				continue
			}
			db, err := strconv.Atoi(strings.TrimPrefix(name, "db"))
			if err != nil {
				continue
			}
			fields := parseInfoFields(values)
			if keys, ok := fields["keys"]; ok {
				if n, err := strconv.ParseInt(keys, 10, 64); err == nil {
					keyCounts[db] = n
				}
			}
		}
	}
	count := 16
	if cfg, err := s.client.ConfigGet(ctx, "databases").Result(); err == nil {
		if n, err := strconv.Atoi(cfg["databases"]); err == nil && n > 0 {
			count = n
		}
	}
	items := make([]databaseOption, 0, count)
	for db := 0; db < count; db++ {
		items = append(items, databaseOption{
			Value: strconv.Itoa(db),
			Label: "Database " + strconv.Itoa(db),
			Keys:  keyCounts[db],
		})
	}
	return plugin.Page[databaseOption]{Items: items}, nil
}

func infoRoute(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	info, err := s.client.Info(ctx).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	return parseInfo(info), nil
}

func listKeys(rc *plugin.RequestContext) (any, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	pattern := keyScanPattern(req.Search(), sr.session.opts.KeyPattern)
	cursor, err := scanCursor(req.Cursor)
	if err != nil {
		return nil, err
	}
	limit := keyPageLimit(req.Limit, sr.session.opts.ScanCount)
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	scan := func(ctx context.Context, cursor uint64, match string, count int64) ([]string, uint64, error) {
		return sr.client.Scan(ctx, cursor, match, count).Result()
	}
	keys, next, err := scanKeyPage(ctx, scan, cursor, pattern, limit)
	if err != nil {
		return nil, err
	}
	items, err := keyEntries(ctx, sr.client, keys)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool { return natsort.Less(items[i].Key, items[j].Key) })
	nextCursor := ""
	if next != 0 {
		nextCursor = strconv.FormatUint(next, 10)
	}
	return plugin.Page[keyEntry]{Items: items, NextCursor: nextCursor}, nil
}

// keyScanPattern resolves the server-side SCAN MATCH pattern. A bare search term
// becomes a substring glob so filtering stays in Redis instead of the browser.
func keyScanPattern(search, configured string) string {
	pattern := strings.TrimSpace(search)
	if pattern == "" {
		pattern = strings.TrimSpace(configured)
	}
	if pattern == "" {
		return "*"
	}
	if !strings.ContainsAny(pattern, "*?[") {
		pattern = "*" + pattern + "*"
	}
	return pattern
}

// keyPageLimit clamps the per-page key count to the configured scan count and to
// maxKeysPerPage, so no request can ask the key browser for an unbounded page.
func keyPageLimit(requested, scanCount int) int {
	limit := requested
	if limit <= 0 {
		limit = defaultScanCount
	}
	if scanCount > 0 && limit > scanCount {
		limit = scanCount
	}
	if limit > maxKeysPerPage {
		limit = maxKeysPerPage
	}
	if limit <= 0 {
		limit = defaultScanCount
	}
	return limit
}

// scanKeyPage collects one bounded page of keys. It stops at the first of: the
// cursor completing a full pass, the page reaching limit keys, or
// maxScanBatchesPerPage SCAN round trips. The last condition is what keeps a
// selective pattern over a huge keyspace from traversing everything in a single
// request: the page comes back short (possibly empty) with a non-zero cursor and
// the caller resumes from there.
//
// Whole batches are consumed because the cursor SCAN returns advances past the
// entire batch, so dropping part of one to honor the limit would lose those keys.
// A batch may therefore push the page slightly over limit.
func scanKeyPage(ctx context.Context, scan keyScanner, cursor uint64, pattern string, limit int) ([]string, uint64, error) {
	keys := make([]string, 0, limit)
	seen := make(map[string]struct{}, limit)
	next := cursor
	for batch := 0; batch < maxScanBatchesPerPage; batch++ {
		found, nextCursor, err := scan(ctx, next, pattern, int64(limit))
		if err != nil {
			return nil, 0, redisErr(err)
		}
		next = nextCursor
		for _, key := range found {
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			keys = append(keys, key)
		}
		if next == 0 || len(keys) >= limit {
			break
		}
	}
	return keys, next, nil
}

func listClients(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	raw, err := s.client.ClientList(ctx).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	rows := parseClientList(raw)
	for _, row := range rows {
		row["_id"] = fmt.Sprint(row["id"])
	}
	return plugin.PageRows(rc, rows)
}

func listChannels(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	pattern := req.Search()
	if pattern == "" {
		pattern = "*"
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	channels, err := s.client.PubSubChannels(ctx, pattern).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	counts, err := s.client.PubSubNumSub(ctx, channels...).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	rows := make([]map[string]any, 0, len(channels))
	for _, channel := range channels {
		rows = append(rows, map[string]any{"name": channel, "subscribers": counts[channel]})
	}
	return plugin.PageRows(rc, rows)
}

func terminalStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := redisSession(rc)
	if err != nil {
		return err
	}
	db, err := selectedDatabase(rc, s.opts.Database)
	if err != nil {
		return err
	}
	sr := scopedRedisForDB(s, db, true)
	defer sr.Close()
	return runConsole(client, "\nRedis console\n", redisPrompt(sr.database), func(command string) string {
		result, err := executeCommand(client.Context(), sr.session, sr.client, sqldb.QueryRequest{Query: command})
		rc.Audit(commandAuditResult(err), commandAuditParams(command, result, err), err)
		if err != nil {
			return terminalError(err)
		}
		return formatTerminalResult(result)
	})
}

func monitorStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := redisSession(rc)
	if err != nil {
		return err
	}
	db, err := selectedDatabase(rc, s.opts.Database)
	if err != nil {
		return err
	}
	mc := newMonitorConn(s, db)
	feed := make(chan string, 256)
	monitor := mc.conn.Monitor(client.Context(), feed)
	if err := monitor.Err(); err != nil {
		mc.Close()
		return redisErr(err)
	}
	queue := newMonitorQueue(monitorQueueLimit)
	stopDrain := make(chan struct{})
	drained := make(chan struct{})
	go drainMonitorFeed(feed, queue, stopDrain, drained)
	monitor.Start()
	// Closing the dedicated connection is what unblocks the monitor reader, which
	// otherwise parks in a blocking read holding Stop()'s mutex on an idle server.
	// Close runs before Stop, and the feed keeps draining until the reader is gone.
	defer func() {
		mc.Close()
		monitor.Stop()
		close(stopDrain)
		<-drained
	}()
	if err := writeMonitorLines(client, []string{monitorLine(time.Now(), fmt.Sprintf("Redis MONITOR started. Showing server-wide command traffic; selected database is %d.", db))}, 0); err != nil {
		return err
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-client.Context().Done():
			return nil
		case <-ticker.C:
			if err := monitor.Err(); err != nil {
				return redisErr(err)
			}
		case <-queue.ready:
			lines, dropped := queue.take()
			if err := writeMonitorLines(client, lines, dropped); err != nil {
				if client.Context().Err() != nil || errors.Is(err, io.ErrClosedPipe) {
					return nil
				}
				return err
			}
		}
	}
}

// monitorQueueLimit bounds the MONITOR lines waiting for a slow viewer; the
// Redis connection is always read so the server never buffers for us.
var monitorQueueLimit = 10000

// drainMonitorFeed moves go-redis's MONITOR feed into the bounded queue. The
// go-redis reader blocks on a full channel, so this keeps receiving after the
// stream ends until the reader has been quiet long enough to have exited.
func drainMonitorFeed(feed <-chan string, queue *monitorQueue, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case line := <-feed:
			if line != "" && line != "OK" {
				at, text := splitMonitorTime(line, time.Now())
				queue.push(monitorLine(at, text))
			}
		case <-stop:
			for {
				select {
				case <-feed:
				case <-time.After(200 * time.Millisecond):
					return
				}
			}
		}
	}
}

type monitorQueue struct {
	mu      sync.Mutex
	lines   []string
	limit   int
	dropped int
	ready   chan struct{}
}

func newMonitorQueue(limit int) *monitorQueue {
	return &monitorQueue{limit: limit, ready: make(chan struct{}, 1)}
}

func (q *monitorQueue) push(line string) {
	q.mu.Lock()
	if len(q.lines) >= q.limit {
		q.dropped++
	} else {
		q.lines = append(q.lines, line)
	}
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *monitorQueue) take() ([]string, int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	lines, dropped := q.lines, q.dropped
	q.lines, q.dropped = nil, 0
	return lines, dropped
}

// MONITOR prefixes each command with the server's epoch time
// ("1700000000.123456 [0 127.0.0.1:5000] ..."); it becomes the line timestamp.
func splitMonitorTime(line string, fallback time.Time) (time.Time, string) {
	head, rest, ok := strings.Cut(line, " ")
	if !ok {
		return fallback, line
	}
	sec, frac, _ := strings.Cut(head, ".")
	s, err := strconv.ParseInt(sec, 10, 64)
	if err != nil || s <= 0 {
		return fallback, line
	}
	var ns int64
	if frac != "" {
		if ns, err = strconv.ParseInt((frac + "000000000")[:9], 10, 64); err != nil {
			return fallback, line
		}
	}
	return time.Unix(s, ns), rest
}

func monitorLine(at time.Time, line string) string {
	return at.UTC().Format(time.RFC3339Nano) + " " + strings.ReplaceAll(line, "\n", " ")
}

func writeMonitorLines(w io.Writer, lines []string, dropped int) error {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if dropped > 0 {
		fmt.Fprintf(&b, "%s [shellcn] %d lines dropped: the viewer could not keep up\n", time.Now().UTC().Format(time.RFC3339Nano), dropped)
	}
	if b.Len() == 0 {
		return nil
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func completionRoute(*plugin.RequestContext) (any, error) {
	commands := []string{
		"GET", "SET", "DEL", "EXISTS", "EXPIRE", "TTL", "TYPE", "SCAN", "KEYS",
		"HGETALL", "HGET", "HSET", "HDEL", "LRANGE", "LPUSH", "RPUSH", "LPOP", "RPOP",
		"SMEMBERS", "SADD", "SREM", "ZRANGE", "ZADD", "ZREM", "XINFO", "XRANGE",
		"INFO", "CLIENT LIST", "PUBSUB CHANNELS", "PING",
	}
	items := make([]sqldb.CompletionItem, 0, len(commands))
	for _, command := range commands {
		items = append(items, sqldb.CompletionItem{Label: command, Type: "keyword"})
	}
	return items, nil
}

func executeCommandRequest(parent context.Context, s *Session, req sqldb.QueryRequest) (sqldb.QueryResult, error) {
	return executeCommand(parent, s, s.client, req)
}

func executeCommand(parent context.Context, s *Session, client *redisclient.Client, req sqldb.QueryRequest) (sqldb.QueryResult, error) {
	if err := s.ensureOpen(); err != nil {
		return sqldb.QueryResult{}, err
	}
	args, err := parseCommand(req.Query)
	if err != nil {
		return sqldb.QueryResult{}, err
	}
	if len(args) == 0 {
		return sqldb.QueryResult{}, fmt.Errorf("%w: command is empty", plugin.ErrInvalidInput)
	}
	command := strings.ToUpper(args[0])
	if command == "SELECT" {
		return sqldb.QueryResult{}, fmt.Errorf("%w: use the Database selector to change databases", plugin.ErrInvalidInput)
	}
	if s.opts.ReadOnly && !isReadOnlyCommand(args) {
		return sqldb.QueryResult{}, fmt.Errorf("%w: read-only mode blocks write commands", plugin.ErrForbidden)
	}
	if s.opts.RequireConfirm && !req.Confirm && isDestructiveCommand(args) {
		return sqldb.QueryResult{}, confirmationError{message: "command requires confirmation"}
	}
	ctx, cancel := commandContext(parent, s)
	defer cancel()
	start := time.Now()
	values := make([]any, len(args))
	for i, arg := range args {
		values[i] = arg
	}
	value, err := client.Do(ctx, values...).Result()
	if err != nil {
		return sqldb.QueryResult{}, redisErr(err)
	}
	columns, rows := commandRows(value)
	return sqldb.QueryResult{
		Columns:    columns,
		Rows:       rows,
		RowCount:   int64(len(rows)),
		ElapsedMS:  time.Since(start).Milliseconds(),
		Statement:  req.Query,
		CommandTag: command,
	}, nil
}

func commandRows(value any) ([]string, [][]any) {
	normalized := normalizeRedisValue(value)
	switch v := normalized.(type) {
	case []any:
		rows := make([][]any, 0, len(v))
		for i, item := range v {
			rows = append(rows, []any{i, formatCell(item)})
		}
		return []string{"index", "value"}, rows
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		rows := make([][]any, 0, len(keys))
		for _, key := range keys {
			rows = append(rows, []any{key, formatCell(v[key])})
		}
		return []string{"key", "value"}, rows
	default:
		return []string{"value"}, [][]any{{formatCell(v)}}
	}
}

func normalizeRedisValue(value any) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, normalizeRedisValue(item))
		}
		return out
	case []string:
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, item)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for key, item := range v {
			out[fmt.Sprint(key)] = normalizeRedisValue(item)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			out[key] = normalizeRedisValue(item)
		}
		return out
	case []byte:
		return string(v)
	case nil:
		return nil
	default:
		return v
	}
}

func formatCell(value any) any {
	switch v := value.(type) {
	case []any, map[string]any:
		raw, err := json.Marshal(v)
		if err == nil {
			return string(raw)
		}
	}
	return value
}

func parseCommand(input string) ([]string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, nil
	}
	args := []string{}
	var b strings.Builder
	var quote rune
	escaped := false
	for _, r := range input {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if b.Len() > 0 {
				args = append(args, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if escaped {
		b.WriteRune('\\')
	}
	if quote != 0 {
		return nil, fmt.Errorf("%w: unterminated quoted argument", plugin.ErrInvalidInput)
	}
	if b.Len() > 0 {
		args = append(args, b.String())
	}
	return args, nil
}

func redisPrompt(database int) string {
	return fmt.Sprintf("redis:%d> ", database)
}

func terminalError(err error) string {
	var confirmErr confirmationError
	if errors.As(err, &confirmErr) {
		return "(error) command requires confirmation; use a non-destructive command or disable required confirmation for this connection\r\n"
	}
	return "(error) " + err.Error() + "\r\n"
}

func formatTerminalResult(result sqldb.QueryResult) string {
	if len(result.Rows) == 0 {
		return "(empty)\r\n"
	}
	var b strings.Builder
	for _, row := range result.Rows {
		if len(result.Columns) == 1 && len(row) == 1 {
			b.WriteString(formatTerminalValue(row[0]))
			b.WriteString("\r\n")
			continue
		}
		for i, value := range row {
			if i > 0 {
				b.WriteString("\t")
			}
			if i < len(result.Columns) {
				b.WriteString(result.Columns[i])
				b.WriteString(": ")
			}
			b.WriteString(formatTerminalValue(value))
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

func formatTerminalValue(value any) string {
	if value == nil {
		return "(nil)"
	}
	switch v := value.(type) {
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

func parseInfo(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if ok {
			out[key] = value
		}
	}
	return out
}

func parseInfoFields(raw string) map[string]string {
	out := map[string]string{}
	for _, field := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(field, "=")
		if ok {
			out[key] = value
		}
	}
	return out
}

func parseClientList(raw string) []map[string]any {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		row := map[string]any{}
		for _, field := range strings.Fields(line) {
			key, value, ok := strings.Cut(field, "=")
			if !ok {
				continue
			}
			row[key] = numericString(value)
		}
		out = append(out, row)
	}
	return out
}

func scanCursor(raw string) (uint64, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: cursor must be a Redis SCAN cursor", plugin.ErrInvalidInput)
	}
	return n, nil
}

func numericString(value string) any {
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return n
	}
	return value
}

func normalizeType(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "string", "hash", "list", "set", "zset":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return ""
	}
}

func ensureWritable(s *Session) error {
	if s.opts.ReadOnly {
		return fmt.Errorf("%w: read-only mode blocks write operations", plugin.ErrForbidden)
	}
	return nil
}

func isReadOnlyCommand(args []string) bool {
	if len(args) == 0 {
		return true
	}
	command := strings.ToUpper(args[0])
	switch command {
	case "GET", "MGET", "EXISTS", "TTL", "PTTL", "TYPE", "SCAN", "SSCAN", "HSCAN", "ZSCAN", "KEYS",
		"HGET", "HGETALL", "HMGET", "HLEN", "HKEYS", "HVALS", "LRANGE", "LLEN", "SMEMBERS", "SCARD",
		"ZRANGE", "ZREVRANGE", "ZCARD", "ZSCORE", "XLEN", "XRANGE", "XREVRANGE", "INFO", "CLIENT", "PUBSUB",
		"PING", "ECHO", "DBSIZE", "MEMORY", "OBJECT":
		if command == "CLIENT" {
			return len(args) > 1 && strings.EqualFold(args[1], "LIST")
		}
		if command == "MEMORY" {
			return len(args) > 1 && strings.EqualFold(args[1], "USAGE")
		}
		if command == "OBJECT" {
			return len(args) > 1 && (strings.EqualFold(args[1], "ENCODING") || strings.EqualFold(args[1], "IDLETIME") || strings.EqualFold(args[1], "FREQ"))
		}
		return true
	default:
		return false
	}
}

func isDestructiveCommand(args []string) bool {
	return !isReadOnlyCommand(args)
}

func commandAuditResult(err error) plugin.AuditResult {
	if err == nil {
		return plugin.AuditAllowed
	}
	var confirmErr confirmationError
	if errors.As(err, &confirmErr) {
		return plugin.AuditDenied
	}
	if errors.Is(err, plugin.ErrForbidden) {
		return plugin.AuditDenied
	}
	return plugin.AuditError
}

func commandAuditParams(command string, result sqldb.QueryResult, err error) map[string]string {
	params := map[string]string{
		"command": commandName(command),
		"hash":    sqldb.QueryHash(command),
	}
	if result.ElapsedMS > 0 {
		params["elapsedMs"] = strconv.FormatInt(result.ElapsedMS, 10)
	}
	if err != nil {
		params["error"] = err.Error()
	}
	return params
}

func commandName(command string) string {
	args, err := parseCommand(command)
	if err != nil || len(args) == 0 {
		return ""
	}
	return strings.ToUpper(args[0])
}

func commandContext(parent context.Context, s *Session) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, s.opts.Timeout)
}

func redisErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, redisclient.Nil) {
		return plugin.ErrNotFound
	}
	return fmt.Errorf("%w: %v", plugin.ErrUnavailable, err)
}
