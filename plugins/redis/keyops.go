package redis

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// maxTTLSeconds keeps an expiry inside what EXPIRE accepts once Redis turns it
// into milliseconds.
const maxTTLSeconds = 1 << 40

type expireResult struct {
	OK  bool  `json:"ok"`
	TTL int64 `json:"ttl"`
}

type keyTargetResult struct {
	OK  bool   `json:"ok"`
	Key string `json:"key"`
}

func keyOpRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "redis.key.expire", Method: plugin.MethodPut, Path: "/keys/{key}/expire", Permission: "redis.keys.write", Risk: plugin.RiskWrite, AuditEvent: "redis.key.expire", Handle: expireKey},
		{ID: "redis.key.rename", Method: plugin.MethodPost, Path: "/keys/{key}/rename", Permission: "redis.keys.write", Risk: plugin.RiskWrite, AuditEvent: "redis.key.rename", Handle: renameKey},
		{ID: "redis.key.copy", Method: plugin.MethodPost, Path: "/keys/{key}/copy", Permission: "redis.keys.write", Risk: plugin.RiskWrite, AuditEvent: "redis.key.copy", Handle: copyKey},
	}
}

// writableKey opens the scoped client for a route that changes the key named
// in the path.
func writableKey(rc *plugin.RequestContext) (*scopedRedis, string, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, "", err
	}
	if err := ensureWritable(sr.session); err != nil {
		sr.Close()
		return nil, "", err
	}
	key, err := keyFromParams(rc)
	if err != nil {
		sr.Close()
		return nil, "", err
	}
	return sr, key, nil
}

// expireKey sets a key's time to live in seconds, or removes it when ttl is
// zero or less.
func expireKey(rc *plugin.RequestContext) (any, error) {
	sr, key, err := writableKey(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	var req struct {
		TTL int64 `json:"ttl"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if req.TTL > maxTTLSeconds {
		return nil, fmt.Errorf("%w: the expiry is too far in the future", plugin.ErrInvalidInput)
	}
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	if req.TTL <= 0 {
		exists, err := sr.client.Exists(ctx, key).Result()
		if err != nil {
			return nil, redisErr(err)
		}
		if exists == 0 {
			return nil, plugin.ErrNotFound
		}
		if err := sr.client.Persist(ctx, key).Err(); err != nil {
			return nil, redisErr(err)
		}
		return expireResult{OK: true, TTL: -1}, nil
	}
	set, err := sr.client.Expire(ctx, key, time.Duration(req.TTL)*time.Second).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	if !set {
		return nil, plugin.ErrNotFound
	}
	return expireResult{OK: true, TTL: req.TTL}, nil
}

type keyTarget struct {
	To string `json:"to"`
}

func targetKey(rc *plugin.RequestContext, from string) (string, error) {
	var req keyTarget
	if err := rc.Bind(&req); err != nil {
		return "", err
	}
	if req.To == "" || strings.ContainsRune(req.To, 0) {
		return "", fmt.Errorf("%w: enter the new key name", plugin.ErrInvalidInput)
	}
	if req.To == from {
		return "", fmt.Errorf("%w: the new name is the same as the current one", plugin.ErrInvalidInput)
	}
	return req.To, nil
}

// renameKey renames a key without ever replacing another one.
func renameKey(rc *plugin.RequestContext) (any, error) {
	sr, key, err := writableKey(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	to, err := targetKey(rc, key)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	renamed, err := sr.client.RenameNX(ctx, key, to).Result()
	if err != nil {
		return nil, keyOpErr(err)
	}
	if !renamed {
		return nil, fmt.Errorf("%w: a key named %q already exists", plugin.ErrConflict, to)
	}
	wire, _, _ := wireKey(to)
	return keyTargetResult{OK: true, Key: wire}, nil
}

// copyKey duplicates a key with its expiry into a new name, never replacing
// another key.
func copyKey(rc *plugin.RequestContext) (any, error) {
	sr, key, err := writableKey(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	to, err := targetKey(rc, key)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	copied, err := duplicate(ctx, sr.client, key, to, sr.database)
	if err != nil {
		return nil, err
	}
	if !copied {
		return nil, fmt.Errorf("%w: a key named %q already exists", plugin.ErrConflict, to)
	}
	wire, _, _ := wireKey(to)
	return keyTargetResult{OK: true, Key: wire}, nil
}

// duplicate uses COPY (Redis 6.2+) and falls back to DUMP and RESTORE, which
// carries the remaining time to live, on older servers.
func duplicate(ctx context.Context, client *redisclient.Client, from, to string, db int) (bool, error) {
	n, err := client.Copy(ctx, from, to, db, false).Result()
	if err == nil {
		if n == 0 {
			exists, err := client.Exists(ctx, from).Result()
			if err != nil {
				return false, redisErr(err)
			}
			if exists == 0 {
				return false, plugin.ErrNotFound
			}
		}
		return n == 1, nil
	}
	if !unknownCommand(err) {
		return false, keyOpErr(err)
	}
	dump, err := client.Dump(ctx, from).Result()
	if err != nil {
		return false, redisErr(err)
	}
	ttl, err := client.PTTL(ctx, from).Result()
	if err != nil {
		return false, redisErr(err)
	}
	if ttl < 0 {
		ttl = 0
	}
	if err := client.Restore(ctx, to, ttl, dump).Err(); err != nil {
		if strings.Contains(err.Error(), "BUSYKEY") {
			return false, nil
		}
		return false, keyOpErr(err)
	}
	return true, nil
}

func unknownCommand(err error) bool {
	var rerr redisclient.Error
	return errors.As(err, &rerr) && strings.Contains(strings.ToLower(err.Error()), "unknown command")
}

func keyOpErr(err error) error {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such key") {
		return plugin.ErrNotFound
	}
	return redisErr(err)
}
