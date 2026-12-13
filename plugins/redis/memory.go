package redis

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A memory analysis samples the keyspace with SCAN and MEMORY USAGE, never
// KEYS, and stops at whichever comes first: memorySampleKeys keys, the end of
// the keyspace or memoryScanTimeout. Both memory tables of one database share
// a result for memoryCacheTTL, so opening the tab scans once.
const (
	memorySampleKeys  = 10000
	memoryScanBatch   = 500
	memoryTopKeys     = 200
	memoryScanTimeout = 10 * time.Second
	memoryRouteSlack  = 5 * time.Second
	memoryCacheTTL    = 5 * time.Second
	noPrefix          = "(no prefix)"
)

// memoryScanner performs one SCAN round trip; tests bind it to a fake keyspace.
var memoryScanner = func(ctx context.Context, client *redisclient.Client, cursor uint64, match string, count int64) ([]string, uint64, error) {
	return client.Scan(ctx, cursor, match, count).Result()
}

type sampledKey struct {
	key    string
	kind   string
	memory int64
	ttl    int64
}

type prefixUsage struct {
	prefix string
	keys   int64
	memory int64
}

type memoryAnalysis struct {
	at       time.Time
	top      []sampledKey
	prefixes []prefixUsage
	scanned  int
	total    int64
	complete bool
	sizes    map[string]int64
}

type memoryCache struct {
	at       map[int]*memoryAnalysis
	inflight map[int]chan struct{}
}

func listBigKeys(rc *plugin.RequestContext) (any, error) {
	sr, analysis, err := analyzeMemory(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	rows := make([]map[string]any, 0, len(analysis.top))
	for _, k := range analysis.top {
		wire, encoding, label := wireKey(k.key)
		row := map[string]any{
			"_id":    wire,
			"key":    wire,
			"type":   k.kind,
			"memory": k.memory,
			"share":  sharePercent(k.memory, analysis.total),
			"items":  analysis.sizes[k.key],
		}
		if encoding != "" {
			row["key"] = label
		}
		if k.ttl > 0 {
			row["ttl"] = k.ttl
		}
		rows = append(rows, row)
	}
	return plugin.PageRows(rc, rows)
}

func listMemoryPrefixes(rc *plugin.RequestContext) (any, error) {
	sr, analysis, err := analyzeMemory(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	rows := make([]map[string]any, 0, len(analysis.prefixes))
	for _, p := range analysis.prefixes {
		rows = append(rows, map[string]any{
			"_id":    p.prefix,
			"prefix": p.prefix,
			"keys":   p.keys,
			"memory": p.memory,
			"share":  sharePercent(p.memory, analysis.total),
		})
	}
	return plugin.PageRows(rc, rows)
}

func sharePercent(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(part)*1000/float64(total)) / 10
}

// analyzeMemory returns a recent analysis of the selected database, or runs
// one. Concurrent callers wait for the same scan instead of starting another.
func analyzeMemory(rc *plugin.RequestContext) (*scopedRedis, *memoryAnalysis, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, nil, err
	}
	s := sr.session
	for {
		s.mu.Lock()
		if s.memory.at == nil {
			s.memory = memoryCache{at: map[int]*memoryAnalysis{}, inflight: map[int]chan struct{}{}}
		}
		if cached := s.memory.at[sr.database]; cached != nil && time.Since(cached.at) < memoryCacheTTL {
			s.mu.Unlock()
			return sr, cached, nil
		}
		wait, running := s.memory.inflight[sr.database]
		if !running {
			done := make(chan struct{})
			s.memory.inflight[sr.database] = done
			s.mu.Unlock()
			analysis, err := sampleMemory(rc.Ctx, sr)
			s.mu.Lock()
			delete(s.memory.inflight, sr.database)
			if err == nil {
				s.memory.at[sr.database] = analysis
			}
			s.mu.Unlock()
			close(done)
			if err != nil {
				sr.Close()
				return nil, nil, err
			}
			return sr, analysis, nil
		}
		s.mu.Unlock()
		select {
		case <-wait:
		case <-rc.Ctx.Done():
			sr.Close()
			return nil, nil, rc.Ctx.Err()
		}
	}
}

func sampleMemory(parent context.Context, sr *scopedRedis) (*memoryAnalysis, error) {
	ctx, cancel := context.WithTimeout(parent, memoryScanTimeout)
	defer cancel()
	pattern := keyScanPattern("", sr.session.opts.KeyPattern)
	analysis := &memoryAnalysis{at: time.Now()}
	prefixes := map[string]*prefixUsage{}
	var sampled []sampledKey
	var cursor uint64
	measured := false
	for {
		keys, next, err := memoryScanner(ctx, sr.client, cursor, pattern, memoryScanBatch)
		if err != nil {
			if stopped(parent, ctx) {
				break
			}
			if parent.Err() != nil {
				return nil, parent.Err()
			}
			return nil, redisErr(err)
		}
		batch, ok, err := measureKeys(ctx, sr.client, keys)
		if err != nil {
			if stopped(parent, ctx) {
				break
			}
			return nil, err
		}
		measured = measured || ok
		for _, k := range batch {
			analysis.total += k.memory
			prefix := keyPrefix(k.key)
			usage := prefixes[prefix]
			if usage == nil {
				usage = &prefixUsage{prefix: prefix}
				prefixes[prefix] = usage
			}
			usage.keys++
			usage.memory += k.memory
		}
		sampled = append(sampled, batch...)
		analysis.scanned += len(keys)
		cursor = next
		if cursor == 0 {
			analysis.complete = true
			break
		}
		if analysis.scanned >= memorySampleKeys {
			break
		}
	}
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	if !measured && analysis.scanned > 0 {
		return nil, fmt.Errorf("%w: MEMORY USAGE is not allowed for this user, so key sizes cannot be measured", plugin.ErrForbidden)
	}
	sort.Slice(sampled, func(i, j int) bool { return sampled[i].memory > sampled[j].memory })
	if len(sampled) > memoryTopKeys {
		sampled = sampled[:memoryTopKeys]
	}
	analysis.top = sampled
	analysis.sizes = topSizes(parent, sr.client, sampled, sr.session.opts.Timeout)
	for _, usage := range prefixes {
		analysis.prefixes = append(analysis.prefixes, *usage)
	}
	sort.Slice(analysis.prefixes, func(i, j int) bool { return analysis.prefixes[i].memory > analysis.prefixes[j].memory })
	return analysis, nil
}

// stopped tells a scan that ran out of time (keep what was sampled) from one
// whose caller went away.
func stopped(parent, ctx context.Context) bool {
	return parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded)
}

// measureKeys reads the memory, type and expiry of one SCAN batch in a single
// pipeline. ok is false when the server refused every MEMORY USAGE.
func measureKeys(ctx context.Context, client *redisclient.Client, keys []string) ([]sampledKey, bool, error) {
	if len(keys) == 0 {
		return nil, false, nil
	}
	pipe := client.Pipeline()
	mem := make([]*redisclient.IntCmd, len(keys))
	kinds := make([]*redisclient.StatusCmd, len(keys))
	ttls := make([]*redisclient.DurationCmd, len(keys))
	for i, key := range keys {
		mem[i] = pipe.MemoryUsage(ctx, key)
		kinds[i] = pipe.Type(ctx, key)
		ttls[i] = pipe.TTL(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil && ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	out := make([]sampledKey, 0, len(keys))
	ok := false
	for i, key := range keys {
		bytes, err := mem[i].Result()
		if err != nil {
			continue
		}
		ok = true
		kind, _ := kinds[i].Result()
		if kind == "none" {
			continue
		}
		ttl, _ := ttls[i].Result()
		out = append(out, sampledKey{key: key, kind: kind, memory: bytes, ttl: int64(ttl.Seconds())})
	}
	return out, ok, nil
}

func topSizes(parent context.Context, client *redisclient.Client, keys []sampledKey, timeout time.Duration) map[string]int64 {
	sizes := make(map[string]int64, len(keys))
	if len(keys) == 0 {
		return sizes
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	pipe := client.Pipeline()
	cmds := make([]*redisclient.IntCmd, len(keys))
	for i, k := range keys {
		cmds[i] = queueKeySize(ctx, pipe, k.key, k.kind)
	}
	_, _ = pipe.Exec(ctx)
	for i, k := range keys {
		if cmds[i] == nil {
			continue
		}
		if n, err := cmds[i].Result(); err == nil {
			sizes[k.key] = n
		}
	}
	return sizes
}

// keyPrefix groups a key under its first namespace segment, "user:*" for
// "user:42:name".
func keyPrefix(key string) string {
	head, _, found := strings.Cut(key, ":")
	if !found || head == "" {
		return noPrefix
	}
	wire, encoding, label := wireKey(head)
	if encoding != "" {
		wire = label
	}
	return wire + ":*"
}
