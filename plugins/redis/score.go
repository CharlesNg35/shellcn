package redis

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// zscore is a sorted-set score. JSON has no infinity, so ±inf travels as the
// text "inf" / "-inf", the way Redis itself writes it.
type zscore float64

func (z zscore) MarshalJSON() ([]byte, error) {
	switch {
	case math.IsInf(float64(z), 1):
		return []byte(`"inf"`), nil
	case math.IsInf(float64(z), -1):
		return []byte(`"-inf"`), nil
	}
	return json.Marshal(float64(z))
}

func (z *zscore) UnmarshalJSON(b []byte) error {
	var text string
	if err := json.Unmarshal(b, &text); err == nil {
		v, err := parseScore(text)
		if err != nil {
			return err
		}
		*z = zscore(v)
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("%w: a score must be a number, \"inf\" or \"-inf\"", plugin.ErrInvalidInput)
	}
	*z = zscore(v)
	return nil
}

func parseScore(text string) (float64, error) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "inf", "+inf":
		return math.Inf(1), nil
	case "-inf":
		return math.Inf(-1), nil
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(v) {
		return 0, fmt.Errorf("%w: a score must be a number, \"inf\" or \"-inf\"", plugin.ErrInvalidInput)
	}
	return v, nil
}

// redisScore formats a score as a ZADD argument.
func redisScore(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+inf"
	case math.IsInf(v, -1):
		return "-inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
