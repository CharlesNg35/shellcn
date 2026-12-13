package redis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// loadedValue is a key's value exactly as the read route gave it to the
// editor. A save carrying it only goes through while the key still holds that
// value, so a change made elsewhere in the meantime is never overwritten
// unseen.
type loadedValue struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

func (l *loadedValue) check(ctx context.Context, s *Session, tx redisclient.Cmdable, key string) error {
	kind, err := tx.Type(ctx, key).Result()
	if err != nil {
		return redisErr(err)
	}
	if kind == "none" {
		return fmt.Errorf("%w: this key was deleted after you opened it", plugin.ErrConflict)
	}
	if l.Type != "" && kind != l.Type {
		return fmt.Errorf("%w: this key changed from %s to %s after you opened it", plugin.ErrConflict, l.Type, kind)
	}
	value, _, err := readValue(ctx, s, tx, key, kind)
	if err != nil {
		return err
	}
	current, err := canonicalJSON(wireValue(value))
	if err != nil {
		return err
	}
	loaded, err := canonicalRaw(l.Value)
	if err != nil {
		return fmt.Errorf("%w: the loaded value is not valid JSON", plugin.ErrInvalidInput)
	}
	if !bytes.Equal(current, loaded) {
		return fmt.Errorf("%w: this key changed after you opened it", plugin.ErrConflict)
	}
	return nil
}

// wireValue is a value as the read route sends it: text that is not UTF-8
// travels base64 encoded.
func wireValue(value any) any {
	if text, ok := value.(string); ok && !utf8.ValidString(text) {
		return base64.StdEncoding.EncodeToString([]byte(text))
	}
	return value
}

// canonicalJSON renders a value the way it compares: decoded and encoded
// again, so object keys are sorted and numbers share one spelling.
func canonicalJSON(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
	}
	return canonicalRaw(raw)
}

func canonicalRaw(raw json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("null")
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}
