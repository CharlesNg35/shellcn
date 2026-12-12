package redis

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	defaultMemberPage = 100
	maxMemberPage     = 500
)

// memberItem is one field, member or list item of a collection. Binary text
// travels as base64 so an edit writes back exactly the bytes that were read.
type memberItem struct {
	Member         string   `json:"member"`
	MemberEncoding string   `json:"memberEncoding,omitempty"`
	Value          *string  `json:"value,omitempty"`
	ValueEncoding  string   `json:"valueEncoding,omitempty"`
	Score          *zscore  `json:"score,omitempty"`
	Index          *int64   `json:"index,omitempty"`
}

type memberPage struct {
	Type   string       `json:"type"`
	Total  int64        `json:"total"`
	Items  []memberItem `json:"items"`
	Cursor string       `json:"cursor,omitempty"`
}

func wireText(s string) (string, string) {
	if utf8.ValidString(s) {
		return s, ""
	}
	return base64.StdEncoding.EncodeToString([]byte(s)), base64Encoding
}

func fromWire(s, encoding, what string) (string, error) {
	switch encoding {
	case "":
		return s, nil
	case base64Encoding:
		raw, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return "", fmt.Errorf("%w: %s is not valid base64", plugin.ErrInvalidInput, what)
		}
		return string(raw), nil
	default:
		return "", fmt.Errorf("%w: unsupported %s encoding %q", plugin.ErrInvalidInput, what, encoding)
	}
}

func newItem(member string) memberItem {
	it := memberItem{}
	it.Member, it.MemberEncoding = wireText(member)
	return it
}

func (it memberItem) withValue(v string) memberItem {
	wire, enc := wireText(v)
	it.Value, it.ValueEncoding = &wire, enc
	return it
}

// listMembers pages through one collection: SCAN cursors for hashes and sets
// (so a match pattern reaches every member), positions for lists and sorted
// sets (so they keep their order).
func listMembers(rc *plugin.RequestContext) (any, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	key, err := keyFromParams(rc)
	if err != nil {
		return nil, err
	}
	count := int64(defaultMemberPage)
	if n, err := strconv.ParseInt(rc.Param("count"), 10, 64); err == nil && n > 0 {
		count = min(n, maxMemberPage)
	}
	match := rc.Param("match")
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	kind, err := sr.client.Type(ctx, key).Result()
	if err != nil {
		return nil, redisErr(err)
	}
	if kind == "none" {
		return nil, plugin.ErrNotFound
	}
	page, err := readMembers(ctx, sr.client, key, kind, rc.Param("cursor"), count, match)
	if err != nil {
		return nil, err
	}
	page.Type = kind
	page.Total, _ = keySize(ctx, sr.client, key, kind)
	return page, nil
}

func readMembers(ctx context.Context, c *redisclient.Client, key, kind, cursor string, count int64, match string) (memberPage, error) {
	var from uint64
	if cursor != "" {
		n, err := strconv.ParseUint(cursor, 10, 64)
		if err != nil {
			return memberPage{}, fmt.Errorf("%w: invalid cursor", plugin.ErrInvalidInput)
		}
		from = n
	}
	page := memberPage{Items: []memberItem{}}
	next := func(n uint64) {
		if n != 0 {
			page.Cursor = strconv.FormatUint(n, 10)
		}
	}
	switch kind {
	case "hash":
		n, err := scanUntil(from, count, match, func(cur uint64) ([]string, uint64, error) {
			return c.HScan(ctx, key, cur, match, count).Result()
		}, func(batch []string) int {
			for i := 0; i+1 < len(batch); i += 2 {
				page.Items = append(page.Items, newItem(batch[i]).withValue(batch[i+1]))
			}
			return len(page.Items)
		})
		if err != nil {
			return page, err
		}
		next(n)
	case "set":
		n, err := scanUntil(from, count, match, func(cur uint64) ([]string, uint64, error) {
			return c.SScan(ctx, key, cur, match, count).Result()
		}, func(batch []string) int {
			for _, m := range batch {
				page.Items = append(page.Items, newItem(m))
			}
			return len(page.Items)
		})
		if err != nil {
			return page, err
		}
		next(n)
	case "zset":
		if match != "" {
			n, err := scanUntil(from, count, match, func(cur uint64) ([]string, uint64, error) {
				return c.ZScan(ctx, key, cur, match, count).Result()
			}, func(batch []string) int {
				for i := 0; i+1 < len(batch); i += 2 {
					parsed, _ := parseScore(batch[i+1])
					score := zscore(parsed)
					it := newItem(batch[i])
					it.Score = &score
					page.Items = append(page.Items, it)
				}
				return len(page.Items)
			})
			if err != nil {
				return page, err
			}
			next(n)
			break
		}
		zs, err := c.ZRangeWithScores(ctx, key, int64(from), int64(from)+count-1).Result()
		if err != nil {
			return page, redisErr(err)
		}
		for _, z := range zs {
			it := newItem(fmt.Sprint(z.Member))
			score := zscore(z.Score)
			it.Score = &score
			page.Items = append(page.Items, it)
		}
		if int64(len(zs)) == count {
			next(from + uint64(count))
		}
	case "list":
		values, err := c.LRange(ctx, key, int64(from), int64(from)+count-1).Result()
		if err != nil {
			return page, redisErr(err)
		}
		for i, v := range values {
			it := newItem(v)
			idx := int64(from) + int64(i)
			it.Index = &idx
			page.Items = append(page.Items, it)
		}
		if int64(len(values)) == count {
			next(from + uint64(count))
		}
	default:
		return page, fmt.Errorf("%w: %s values have no members to page through", plugin.ErrInvalidInput, kind)
	}
	return page, nil
}

// maxScanRounds bounds one request: a pattern matching nothing in a huge
// collection returns an empty page with a cursor instead of scanning it all.
const maxScanRounds = 50

// scanUntil keeps scanning while a pattern filters out most members, since
// SCAN's COUNT is how many it looks at, not how many it returns.
func scanUntil(from uint64, count int64, match string, scan func(uint64) ([]string, uint64, error), add func([]string) int) (uint64, error) {
	cur := from
	for round := 0; ; round++ {
		batch, n, err := scan(cur)
		if err != nil {
			return 0, redisErr(err)
		}
		cur = n
		got := add(batch)
		if cur == 0 || match == "" || int64(got) >= count || round+1 >= maxScanRounds {
			return cur, nil
		}
	}
}

type memberRequest struct {
	Type             string   `json:"type"`
	Member           string   `json:"member"`
	MemberEncoding   string   `json:"memberEncoding"`
	Value            string   `json:"value"`
	ValueEncoding    string   `json:"valueEncoding"`
	Previous         *string  `json:"previous"`
	PreviousEncoding string   `json:"previousEncoding"`
	Score            *zscore  `json:"score"`
	Index            *int64   `json:"index"`
}

type memberOp struct {
	kind, member, value string
	previous            *string
	score               float64
	index               *int64
}

func bindMember(rc *plugin.RequestContext) (*scopedRedis, string, memberOp, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, "", memberOp{}, err
	}
	fail := func(err error) (*scopedRedis, string, memberOp, error) {
		sr.Close()
		return nil, "", memberOp{}, err
	}
	if err := ensureWritable(sr.session); err != nil {
		return fail(err)
	}
	key, err := keyFromParams(rc)
	if err != nil {
		return fail(err)
	}
	var req memberRequest
	if err := rc.Bind(&req); err != nil {
		return fail(err)
	}
	op := memberOp{kind: normalizeType(req.Type), index: req.Index}
	if op.kind == "" || op.kind == "string" {
		return fail(fmt.Errorf("%w: type must be hash, set, zset or list", plugin.ErrInvalidInput))
	}
	if op.member, err = fromWire(req.Member, req.MemberEncoding, "member"); err != nil {
		return fail(err)
	}
	if op.value, err = fromWire(req.Value, req.ValueEncoding, "value"); err != nil {
		return fail(err)
	}
	if req.Previous != nil {
		prev, err := fromWire(*req.Previous, req.PreviousEncoding, "previous member")
		if err != nil {
			return fail(err)
		}
		op.previous = &prev
	}
	if req.Score != nil {
		op.score = float64(*req.Score)
	}
	return sr, key, op, nil
}

// The member scripts run each check and the change as one step, so another
// client cannot slip in between: a missing key is never created, a key of
// another type is never touched, a member someone else removed is not brought
// back, and a rename never overwrites an existing member. A rename adds the
// new member before removing the old one, so the key and its TTL survive.
var (
	memberWriteScript = redisclient.NewScript(`
local key, kind, member, value, score, hasPrev, prev, index =
  KEYS[1], ARGV[1], ARGV[2], ARGV[3], ARGV[4], ARGV[5], ARGV[6], ARGV[7]
local t = redis.call('TYPE', key)
if type(t) == 'table' then t = t.ok end
if t == 'none' then return 'missing' end
if t ~= kind then return 'type:' .. t end
if kind == 'list' then
  if index == '' then redis.call('RPUSH', key, member) return 'ok' end
  if redis.call('LINDEX', key, index) ~= prev then return 'moved' end
  redis.call('LSET', key, index, member)
  return 'ok'
end
local function has(m)
  if kind == 'hash' then return redis.call('HEXISTS', key, m) == 1 end
  if kind == 'set' then return redis.call('SISMEMBER', key, m) == 1 end
  return redis.call('ZSCORE', key, m) ~= false
end
if hasPrev == '1' then
  if not has(prev) then return 'gone' end
  if prev ~= member and has(member) then return 'taken' end
elseif has(member) then
  return 'taken'
end
if kind == 'hash' then redis.call('HSET', key, member, value)
elseif kind == 'set' then redis.call('SADD', key, member)
else redis.call('ZADD', key, score, member) end
if hasPrev == '1' and prev ~= member then
  if kind == 'hash' then redis.call('HDEL', key, prev)
  elseif kind == 'set' then redis.call('SREM', key, prev)
  else redis.call('ZREM', key, prev) end
end
return 'ok'`)
	memberDeleteScript = redisclient.NewScript(`
local key, kind, member, index, marker = KEYS[1], ARGV[1], ARGV[2], ARGV[3], ARGV[4]
local t = redis.call('TYPE', key)
if type(t) == 'table' then t = t.ok end
if t == 'none' then return 'missing' end
if t ~= kind then return 'type:' .. t end
if kind == 'list' then
  if redis.call('LINDEX', key, index) ~= member then return 'moved' end
  redis.call('LSET', key, index, marker)
  redis.call('LREM', key, 1, marker)
elseif kind == 'hash' then redis.call('HDEL', key, member)
elseif kind == 'set' then redis.call('SREM', key, member)
else redis.call('ZREM', key, member) end
return 'ok'`)
)

func memberResult(status any, err error, op memberOp) error {
	if err != nil {
		return redisErr(err)
	}
	text, _ := status.(string)
	switch {
	case text == "ok":
		return nil
	case text == "missing":
		return fmt.Errorf("%w: the key no longer exists", plugin.ErrNotFound)
	case strings.HasPrefix(text, "type:"):
		return fmt.Errorf("%w: the key is now a %s, not a %s", plugin.ErrConflict, strings.TrimPrefix(text, "type:"), op.kind)
	case text == "moved":
		return fmt.Errorf("%w: the list changed since it was loaded; reload it and try again", plugin.ErrConflict)
	case text == "gone":
		return fmt.Errorf("%w: the member was removed by someone else; reload and try again", plugin.ErrConflict)
	case text == "taken":
		return fmt.Errorf("%w: %q already exists", plugin.ErrConflict, op.member)
	}
	return fmt.Errorf("%w: unexpected reply %v", plugin.ErrUnavailable, status)
}

func writeMemberRoute(rc *plugin.RequestContext) (any, error) {
	sr, key, op, err := bindMember(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	if op.kind == "list" && op.index != nil && op.previous == nil {
		return nil, fmt.Errorf("%w: previous is required to edit a list item", plugin.ErrInvalidInput)
	}
	hasPrev, prev, index := "0", "", ""
	if op.previous != nil {
		hasPrev, prev = "1", *op.previous
	}
	if op.index != nil {
		index = strconv.FormatInt(*op.index, 10)
	}
	status, err := memberWriteScript.Run(ctx, sr.client, []string{key},
		op.kind, op.member, op.value, redisScore(op.score), hasPrev, prev, index).Result()
	if err := memberResult(status, err, op); err != nil {
		return nil, err
	}
	return actionResult{OK: true}, nil
}

func deleteMemberRoute(rc *plugin.RequestContext) (any, error) {
	sr, key, op, err := bindMember(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	index := ""
	if op.kind == "list" {
		if op.index == nil {
			return nil, fmt.Errorf("%w: index is required to delete a list item", plugin.ErrInvalidInput)
		}
		index = strconv.FormatInt(*op.index, 10)
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	marker := "\x00shellcn-delete-" + base64.StdEncoding.EncodeToString(b[:])
	status, err := memberDeleteScript.Run(ctx, sr.client, []string{key}, op.kind, op.member, index, marker).Result()
	if err := memberResult(status, err, op); err != nil {
		return nil, err
	}
	return actionResult{OK: true}, nil
}
