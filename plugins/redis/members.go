package redis

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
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
	Score          *float64 `json:"score,omitempty"`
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
					score, _ := strconv.ParseFloat(batch[i+1], 64)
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
			score := z.Score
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
	Score            *float64 `json:"score"`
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
		op.score = *req.Score
	}
	return sr, key, op, nil
}

// checkKind refuses a member write to a missing key or one of another type,
// so a member edit never creates or clobbers a key.
func checkKind(ctx context.Context, c *redisclient.Client, key, want string) error {
	kind, err := c.Type(ctx, key).Result()
	if err != nil {
		return redisErr(err)
	}
	if kind == "none" {
		return fmt.Errorf("%w: the key no longer exists", plugin.ErrNotFound)
	}
	if kind != want {
		return fmt.Errorf("%w: the key is now a %s, not a %s", plugin.ErrConflict, kind, want)
	}
	return nil
}

func writeMemberRoute(rc *plugin.RequestContext) (any, error) {
	sr, key, op, err := bindMember(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	c := sr.client
	if err := checkKind(ctx, c, key, op.kind); err != nil {
		return nil, err
	}
	if op.kind == "list" {
		return actionResult{OK: true}, setListItem(ctx, c, key, op)
	}
	renamed := op.previous != nil && *op.previous != op.member
	if renamed {
		taken, err := memberExists(ctx, c, key, op)
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, fmt.Errorf("%w: %q already exists", plugin.ErrConflict, op.member)
		}
	}
	_, err = c.TxPipelined(ctx, func(p redisclient.Pipeliner) error {
		if renamed {
			removeMember(ctx, p, key, op.kind, *op.previous)
		}
		switch op.kind {
		case "hash":
			p.HSet(ctx, key, op.member, op.value)
		case "set":
			p.SAdd(ctx, key, op.member)
		case "zset":
			p.ZAdd(ctx, key, redisclient.Z{Score: op.score, Member: op.member})
		}
		return nil
	})
	return actionResult{OK: true}, redisErr(err)
}

func deleteMemberRoute(rc *plugin.RequestContext) (any, error) {
	sr, key, op, err := bindMember(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	c := sr.client
	if err := checkKind(ctx, c, key, op.kind); err != nil {
		return nil, err
	}
	if op.kind == "list" {
		return actionResult{OK: true}, removeListItem(ctx, c, key, op)
	}
	_, err = c.TxPipelined(ctx, func(p redisclient.Pipeliner) error {
		removeMember(ctx, p, key, op.kind, op.member)
		return nil
	})
	return actionResult{OK: true}, redisErr(err)
}

func memberExists(ctx context.Context, c *redisclient.Client, key string, op memberOp) (bool, error) {
	var (
		ok  bool
		err error
	)
	switch op.kind {
	case "hash":
		ok, err = c.HExists(ctx, key, op.member).Result()
	case "set":
		ok, err = c.SIsMember(ctx, key, op.member).Result()
	case "zset":
		_, err = c.ZScore(ctx, key, op.member).Result()
		ok = err == nil
		if errors.Is(err, redisclient.Nil) {
			err = nil
		}
	}
	return ok, redisErr(err)
}

func removeMember(ctx context.Context, p redisclient.Pipeliner, key, kind, member string) {
	switch kind {
	case "hash":
		p.HDel(ctx, key, member)
	case "set":
		p.SRem(ctx, key, member)
	case "zset":
		p.ZRem(ctx, key, member)
	}
}

// List items are addressed by position, so an edit or delete first checks the
// item there is still the one the user saw; otherwise another client moved it.
var (
	setListItemScript = redisclient.NewScript(`
if redis.call('LINDEX', KEYS[1], ARGV[1]) ~= ARGV[2] then return 0 end
redis.call('LSET', KEYS[1], ARGV[1], ARGV[3])
return 1`)
	removeListItemScript = redisclient.NewScript(`
if redis.call('LINDEX', KEYS[1], ARGV[1]) ~= ARGV[2] then return 0 end
redis.call('LSET', KEYS[1], ARGV[1], ARGV[3])
redis.call('LREM', KEYS[1], 1, ARGV[3])
return 1`)
)

const listMovedMessage = "%w: the list changed since it was loaded; reload it and try again"

func setListItem(ctx context.Context, c *redisclient.Client, key string, op memberOp) error {
	if op.index == nil {
		return redisErr(c.RPush(ctx, key, op.member).Err())
	}
	if op.previous == nil {
		return fmt.Errorf("%w: previous is required to edit a list item", plugin.ErrInvalidInput)
	}
	n, err := setListItemScript.Run(ctx, c, []string{key}, *op.index, *op.previous, op.member).Int()
	if err != nil {
		return redisErr(err)
	}
	if n == 0 {
		return fmt.Errorf(listMovedMessage, plugin.ErrConflict)
	}
	return nil
}

func removeListItem(ctx context.Context, c *redisclient.Client, key string, op memberOp) error {
	if op.index == nil {
		return fmt.Errorf("%w: index is required to delete a list item", plugin.ErrInvalidInput)
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	marker := "\x00shellcn-delete-" + base64.StdEncoding.EncodeToString(b[:])
	n, err := removeListItemScript.Run(ctx, c, []string{key}, *op.index, op.member, marker).Int()
	if err != nil {
		return redisErr(err)
	}
	if n == 0 {
		return fmt.Errorf(listMovedMessage, plugin.ErrConflict)
	}
	return nil
}
