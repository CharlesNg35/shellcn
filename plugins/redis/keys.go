package redis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// keyFromParams returns the key exactly as Redis stores it: whitespace is part
// of a key, and a binary key arrives base64 encoded.
func keyFromParams(rc *plugin.RequestContext) (string, error) {
	key := rc.Param("key")
	if key == "" {
		return "", fmt.Errorf("%w: key is required", plugin.ErrInvalidInput)
	}
	switch rc.Param("keyEncoding") {
	case "":
		return key, nil
	case base64Encoding:
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(raw) == 0 {
			return "", fmt.Errorf("%w: key is not valid base64", plugin.ErrInvalidInput)
		}
		return string(raw), nil
	default:
		return "", fmt.Errorf("%w: unsupported key encoding %q", plugin.ErrInvalidInput, rc.Param("keyEncoding"))
	}
}

// wireKey returns how a key travels to the client: as-is when it is text,
// otherwise base64 with a readable escaped label.
func wireKey(key string) (wire, encoding, label string) {
	if utf8.ValidString(key) {
		return key, "", ""
	}
	return base64.StdEncoding.EncodeToString([]byte(key)), base64Encoding, escapeBinary(key)
}

func escapeBinary(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c < 0x7f && c != '\\' {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, `\x%02x`, c)
	}
	return b.String()
}

func readKey(rc *plugin.RequestContext) (any, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	key, err := keyFromParams(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	return keyValue(ctx, sr.session, sr.client, key)
}

func writeKey(rc *plugin.RequestContext) (any, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	if err := ensureWritable(sr.session); err != nil {
		return nil, err
	}
	key, err := keyFromParams(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Type     string `json:"type"`
		Value    any    `json:"value"`
		Encoding string `json:"encoding"`
		// Original is the value as the editor loaded it (absent for a new key);
		// Force replaces whatever is there now.
		Original *loadedValue `json:"original"`
		Force    bool         `json:"force"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	kind := normalizeType(req.Type)
	if kind == "" {
		kind = "string"
	}
	value, err := parseWriteValue(kind, req.Value, req.Encoding)
	if err != nil {
		return nil, err
	}
	expect := req.Original
	if req.Force {
		expect = nil
	}
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	if err := writeValue(ctx, sr.session, sr.client, key, kind, value, expect); err != nil {
		return nil, err
	}
	return actionResult{OK: true}, nil
}

func deleteKey(rc *plugin.RequestContext) (any, error) {
	sr, err := scopedRedisClient(rc)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	if err := ensureWritable(sr.session); err != nil {
		return nil, err
	}
	key, err := keyFromParams(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, sr.session)
	defer cancel()
	if err := sr.client.Del(ctx, key).Err(); err != nil {
		return nil, redisErr(err)
	}
	return actionResult{OK: true}, nil
}

// keyEntries resolves type, TTL, and size for a batch of keys using two pipelined
// round trips (type+TTL, then size) instead of three sequential calls per key,
// which keeps large key scans responsive.
func keyEntries(ctx context.Context, client *redisclient.Client, keys []string) ([]keyEntry, error) {
	if len(keys) == 0 {
		return []keyEntry{}, nil
	}
	metaPipe := client.Pipeline()
	typeCmds := make([]*redisclient.StatusCmd, len(keys))
	ttlCmds := make([]*redisclient.DurationCmd, len(keys))
	for i, key := range keys {
		typeCmds[i] = metaPipe.Type(ctx, key)
		ttlCmds[i] = metaPipe.TTL(ctx, key)
	}
	// TYPE/TTL never error per key (missing keys report "none"/-2), so a failure
	// here is connection-level.
	if _, err := metaPipe.Exec(ctx); err != nil {
		return nil, redisErr(err)
	}
	sizePipe := client.Pipeline()
	kinds := make([]string, len(keys))
	sizeCmds := make([]*redisclient.IntCmd, len(keys))
	for i, key := range keys {
		kind, err := typeCmds[i].Result()
		if err != nil {
			kind = "none"
		}
		kinds[i] = kind
		sizeCmds[i] = queueKeySize(ctx, sizePipe, key, kind)
	}
	// Size is best-effort metadata; tolerate per-key WRONGTYPE races from keys that
	// changed type between the two pipelines.
	_, _ = sizePipe.Exec(ctx)
	items := make([]keyEntry, 0, len(keys))
	for i, key := range keys {
		if kinds[i] == "none" {
			continue
		}
		ttl, _ := ttlCmds[i].Result()
		var size int64
		if sizeCmds[i] != nil {
			size, _ = sizeCmds[i].Result()
		}
		entry := keyEntry{Type: kinds[i], TTL: int64(ttl.Seconds()), Size: size}
		entry.Key, entry.KeyEncoding, entry.Label = wireKey(key)
		items = append(items, entry)
	}
	return items, nil
}

func queueKeySize(ctx context.Context, pipe redisclient.Pipeliner, key, kind string) *redisclient.IntCmd {
	switch kind {
	case "string":
		return pipe.StrLen(ctx, key)
	case "hash":
		return pipe.HLen(ctx, key)
	case "list":
		return pipe.LLen(ctx, key)
	case "set":
		return pipe.SCard(ctx, key)
	case "zset":
		return pipe.ZCard(ctx, key)
	case "stream":
		return pipe.XLen(ctx, key)
	default:
		return nil
	}
}

func keySize(ctx context.Context, client redisclient.Cmdable, key, kind string) (int64, error) {
	switch kind {
	case "string":
		return client.StrLen(ctx, key).Result()
	case "hash":
		return client.HLen(ctx, key).Result()
	case "list":
		return client.LLen(ctx, key).Result()
	case "set":
		return client.SCard(ctx, key).Result()
	case "zset":
		return client.ZCard(ctx, key).Result()
	case "stream":
		return client.XLen(ctx, key).Result()
	default:
		return 0, nil
	}
}

func keyValue(ctx context.Context, s *Session, client *redisclient.Client, key string) (keyDetail, error) {
	kind, err := client.Type(ctx, key).Result()
	if err != nil {
		return keyDetail{}, redisErr(err)
	}
	if kind == "none" {
		return keyDetail{}, plugin.ErrNotFound
	}
	ttl, err := client.TTL(ctx, key).Result()
	if err != nil {
		return keyDetail{}, redisErr(err)
	}
	encoding, _ := client.ObjectEncoding(ctx, key).Result()
	value, truncated, err := readValue(ctx, s, client, key, kind)
	if err != nil {
		return keyDetail{}, err
	}
	size, _ := keySize(ctx, client, key, kind)
	detail := keyDetail{Type: kind, TTL: int64(ttl.Seconds()), Size: size, Encoding: encoding, Value: value, Truncated: truncated}
	detail.Key, detail.KeyEncoding, detail.Label = wireKey(key)
	if text, ok := value.(string); ok && !utf8.ValidString(text) {
		detail.Value, detail.ValueEncoding = base64.StdEncoding.EncodeToString([]byte(text)), base64Encoding
	} else if !ok && holdsBinary(value) {
		detail.ReadOnly = "This value holds binary data that cannot be edited as text."
	}
	if truncated {
		detail.ReadOnly = truncatedReason(kind, s, size)
	}
	return detail, nil
}

func truncatedReason(kind string, s *Session, size int64) string {
	if kind == "string" {
		return fmt.Sprintf("Showing the first %d of %d bytes. A value this large is read-only here.", stringReadLimit, size)
	}
	return fmt.Sprintf("Showing the first %d of %d items. Saving would keep only what is shown, so this value is read-only here.", s.opts.ValueLimit, size)
}

func holdsBinary(value any) bool {
	switch v := value.(type) {
	case string:
		return !utf8.ValidString(v)
	case []string:
		for _, item := range v {
			if !utf8.ValidString(item) {
				return true
			}
		}
	case map[string]string:
		for key, item := range v {
			if !utf8.ValidString(key) || !utf8.ValidString(item) {
				return true
			}
		}
	case []map[string]any:
		for _, item := range v {
			if holdsBinary(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range v {
			if !utf8.ValidString(key) || holdsBinary(item) {
				return true
			}
		}
	}
	return false
}

func readValue(ctx context.Context, s *Session, client redisclient.Cmdable, key, kind string) (any, bool, error) {
	limit := int64(s.opts.ValueLimit)
	switch kind {
	case "string":
		return readString(ctx, client, key)
	case "hash":
		fields, cursor, err := client.HScan(ctx, key, 0, "", limit).Result()
		if err != nil {
			return nil, false, redisErr(err)
		}
		out := make(map[string]string, len(fields)/2)
		for i := 0; i+1 < len(fields); i += 2 {
			if int64(len(out)) >= limit {
				return out, true, nil
			}
			out[fields[i]] = fields[i+1]
		}
		return out, cursor != 0, nil
	case "list":
		values, err := client.LRange(ctx, key, 0, limit).Result()
		if err != nil {
			return nil, false, redisErr(err)
		}
		if int64(len(values)) > limit {
			return values[:limit], true, nil
		}
		return values, false, nil
	case "set":
		values, cursor, err := client.SScan(ctx, key, 0, "", limit).Result()
		if err != nil {
			return nil, false, redisErr(err)
		}
		truncated := cursor != 0
		if int64(len(values)) > limit {
			values, truncated = values[:limit], true
		}
		sort.Strings(values)
		return values, truncated, nil
	case "zset":
		values, err := client.ZRangeWithScores(ctx, key, 0, limit).Result()
		if err != nil {
			return nil, false, redisErr(err)
		}
		truncated := false
		if int64(len(values)) > limit {
			values, truncated = values[:limit], true
		}
		out := make([]map[string]any, 0, len(values))
		for _, v := range values {
			out = append(out, map[string]any{"member": fmt.Sprint(v.Member), "score": zscore(v.Score)})
		}
		return out, truncated, nil
	case "stream":
		values, err := client.XRangeN(ctx, key, "-", "+", limit+1).Result()
		if err != nil {
			return nil, false, redisErr(err)
		}
		truncated := false
		if int64(len(values)) > limit {
			values, truncated = values[:limit], true
		}
		out := make([]map[string]any, 0, len(values))
		for _, msg := range values {
			out = append(out, map[string]any{"id": msg.ID, "values": msg.Values})
		}
		return out, truncated, nil
	default:
		return nil, false, fmt.Errorf("%w: Redis key type %q is not supported by the key browser", plugin.ErrNotSupported, kind)
	}
}

// readString never buffers more than stringReadLimit bytes of a value, which
// Redis allows to reach 512 MiB.
func readString(ctx context.Context, client redisclient.Cmdable, key string) (any, bool, error) {
	size, err := client.StrLen(ctx, key).Result()
	if err != nil {
		return nil, false, redisErr(err)
	}
	if size <= stringReadLimit {
		value, err := client.Get(ctx, key).Result()
		return value, false, redisErr(err)
	}
	value, err := client.GetRange(ctx, key, 0, stringReadLimit-1).Result()
	if err != nil {
		return nil, false, redisErr(err)
	}
	return trimPartialRune(value), true, nil
}

// trimPartialRune drops a character the cap cut in half; a value that is still
// invalid after that is binary and is returned whole for base64 encoding.
func trimPartialRune(s string) string {
	for cut := 0; cut < utf8.UTFMax && cut < len(s); cut++ {
		if utf8.ValidString(s[:len(s)-cut]) {
			return s[:len(s)-cut]
		}
	}
	return s
}

// writeValue replaces a key in one MULTI under WATCH, so other clients never
// see it missing, its TTL survives to the millisecond, and a concurrent change
// fails the save instead of being overwritten.
func writeValue(ctx context.Context, s *Session, client *redisclient.Client, key, kind string, value any, expect *loadedValue) error {
	err := client.Watch(ctx, func(tx *redisclient.Tx) error {
		if expect != nil {
			if err := expect.check(ctx, s, tx, key); err != nil {
				return err
			}
		}
		if err := ensureFullyLoaded(ctx, s, tx, key); err != nil {
			return err
		}
		expiry, err := readExpiry(ctx, tx, key)
		if err != nil {
			return err
		}
		if beforeWriteCommit != nil {
			beforeWriteCommit()
		}
		_, err = tx.TxPipelined(ctx, func(pipe redisclient.Pipeliner) error {
			queueWrite(ctx, pipe, key, kind, value)
			expiry.restore(ctx, pipe, key)
			return nil
		})
		return err
	}, key)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, redisclient.TxFailedErr):
		return fmt.Errorf("%w: the key changed while saving; reload it and try again", plugin.ErrConflict)
	case errors.Is(err, plugin.ErrConflict), errors.Is(err, plugin.ErrUnavailable), errors.Is(err, plugin.ErrNotFound):
		return err
	default:
		return redisErr(err)
	}
}

// keyExpiry restores a key's expiry after it is rewritten: from its absolute
// time on Redis 7 and later, which is exact, or from the remaining TTL on older
// servers, which lengthens it by the time between reading it and the commit.
type keyExpiry struct {
	at  int64
	ttl time.Duration
}

func readExpiry(ctx context.Context, tx *redisclient.Tx, key string) (keyExpiry, error) {
	at, err := tx.Do(ctx, expireTimeCommand, key).Int64()
	if err == nil {
		return keyExpiry{at: at}, nil
	}
	var unsupported redisclient.Error
	if !errors.As(err, &unsupported) {
		return keyExpiry{}, redisErr(err)
	}
	ttl, err := tx.PTTL(ctx, key).Result()
	if err != nil {
		return keyExpiry{}, redisErr(err)
	}
	return keyExpiry{ttl: ttl}, nil
}

func (e keyExpiry) restore(ctx context.Context, pipe redisclient.Pipeliner, key string) {
	switch {
	case e.at > 0:
		pipe.PExpireAt(ctx, key, time.UnixMilli(e.at))
	case e.ttl > 0:
		pipe.PExpire(ctx, key, e.ttl)
	}
}

// ensureFullyLoaded refuses to replace a value the editor could only show part
// of, because the write would silently drop everything it did not show.
func ensureFullyLoaded(ctx context.Context, s *Session, tx *redisclient.Tx, key string) error {
	kind, err := tx.Type(ctx, key).Result()
	if err != nil {
		return redisErr(err)
	}
	if kind == "none" {
		return nil
	}
	size, err := keySize(ctx, tx, key, kind)
	if err != nil {
		return redisErr(err)
	}
	if kind == "string" && size > stringReadLimit {
		return fmt.Errorf("%w: the value is %d bytes, more than the %d the editor loads; replacing it here would lose data", plugin.ErrConflict, size, stringReadLimit)
	}
	if kind != "string" && size > int64(s.opts.ValueLimit) {
		return fmt.Errorf("%w: the key holds %d items, more than the %d the editor loads; replacing it here would drop the rest", plugin.ErrConflict, size, s.opts.ValueLimit)
	}
	return nil
}

func queueWrite(ctx context.Context, pipe redisclient.Pipeliner, key, kind string, value any) {
	if kind == "string" {
		pipe.Set(ctx, key, value, 0)
		return
	}
	pipe.Del(ctx, key)
	switch v := value.(type) {
	case map[string]string:
		if len(v) > 0 {
			pipe.HSet(ctx, key, v)
		}
	case []string:
		if len(v) == 0 {
			return
		}
		members := make([]any, len(v))
		for i, item := range v {
			members[i] = item
		}
		if kind == "list" {
			pipe.RPush(ctx, key, members...)
		} else {
			pipe.SAdd(ctx, key, members...)
		}
	case []redisclient.Z:
		if len(v) > 0 {
			pipe.ZAdd(ctx, key, v...)
		}
	}
}

// parseWriteValue validates the whole payload before anything is written, so a
// typo is an error instead of a half-replaced key.
func parseWriteValue(kind string, value any, encoding string) (any, error) {
	if encoding != "" && (encoding != base64Encoding || kind != "string") {
		return nil, fmt.Errorf("%w: encoding %q is only supported as base64 for strings", plugin.ErrInvalidInput, encoding)
	}
	switch kind {
	case "string":
		text := stringValue(value)
		if encoding == base64Encoding {
			raw, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				return nil, fmt.Errorf("%w: value is not valid base64", plugin.ErrInvalidInput)
			}
			return string(raw), nil
		}
		return text, nil
	case "hash":
		return stringMapValue(value)
	case "list", "set":
		return stringSliceValue(value)
	case "zset":
		return zsetValue(value)
	default:
		return nil, fmt.Errorf("%w: Redis key type %q cannot be written from the key browser", plugin.ErrNotSupported, kind)
	}
}

func stringValue(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(raw)
}

func jsonPayload(value any) ([]byte, error) {
	if s, ok := value.(string); ok {
		return []byte(s), nil
	}
	return json.Marshal(value)
}

func decodeJSON(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}

// scalarText accepts JSON numbers and booleans where Redis stores text, so
// {"count": 3} saves the field as "3".
func scalarText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case bool:
		if v {
			return "true", true
		}
		return "false", true
	default:
		return "", false
	}
}

func stringMapValue(value any) (map[string]string, error) {
	invalid := func(detail string) error {
		return fmt.Errorf("%w: a hash value must be a JSON object of fields to text values: %s", plugin.ErrInvalidInput, detail)
	}
	raw, err := jsonPayload(value)
	if err != nil {
		return nil, invalid(err.Error())
	}
	var fields map[string]any
	if err := decodeJSON(raw, &fields); err != nil {
		return nil, invalid(err.Error())
	}
	if fields == nil {
		return nil, invalid("got null")
	}
	out := make(map[string]string, len(fields))
	for key, item := range fields {
		text, ok := scalarText(item)
		if !ok {
			return nil, invalid(fmt.Sprintf("field %q is not text", key))
		}
		out[key] = text
	}
	return out, nil
}

func stringSliceValue(value any) ([]string, error) {
	invalid := func(detail string) error {
		return fmt.Errorf("%w: a list or set value must be a JSON array of text values: %s", plugin.ErrInvalidInput, detail)
	}
	raw, err := jsonPayload(value)
	if err != nil {
		return nil, invalid(err.Error())
	}
	var items []any
	if err := decodeJSON(raw, &items); err != nil {
		return nil, invalid(err.Error())
	}
	out := make([]string, 0, len(items))
	for i, item := range items {
		text, ok := scalarText(item)
		if !ok {
			return nil, invalid(fmt.Sprintf("item %d is not text", i))
		}
		out = append(out, text)
	}
	return out, nil
}

func zsetValue(value any) ([]redisclient.Z, error) {
	raw, err := jsonPayload(value)
	if err != nil {
		return nil, fmt.Errorf("%w: sorted set value must be JSON", plugin.ErrInvalidInput)
	}
	var entries []struct {
		Member string `json:"member"`
		Score  zscore `json:"score"`
	}
	if err := json.Unmarshal(raw, &entries); err == nil {
		out := make([]redisclient.Z, 0, len(entries))
		for _, entry := range entries {
			out = append(out, redisclient.Z{Member: entry.Member, Score: float64(entry.Score)})
		}
		return out, nil
	}
	var mapped map[string]zscore
	if err := json.Unmarshal(raw, &mapped); err == nil {
		return zsetFromMap(mapped), nil
	}
	return nil, fmt.Errorf("%w: a sorted set value must be a JSON array of {member, score} or an object of member to score", plugin.ErrInvalidInput)
}

func zsetFromMap(mapped map[string]zscore) []redisclient.Z {
	keys := make([]string, 0, len(mapped))
	for key := range mapped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]redisclient.Z, 0, len(keys))
	for _, key := range keys {
		out = append(out, redisclient.Z{Member: key, Score: float64(mapped[key])})
	}
	return out
}
