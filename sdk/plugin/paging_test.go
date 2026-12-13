package plugin

import (
	"errors"
	"testing"
)

func TestOffsetCursor(t *testing.T) {
	for raw, want := range map[string]int{"": 0, " 40 ": 40, "0": 0} {
		if got, err := OffsetCursor(raw); err != nil || got != want {
			t.Errorf("OffsetCursor(%q) = %d, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"-1", "next", "1.5"} {
		if _, err := OffsetCursor(raw); !errors.Is(err, ErrInvalidCursor) || !errors.Is(err, ErrInvalidInput) {
			t.Errorf("OffsetCursor(%q) = %v, want ErrInvalidCursor", raw, err)
		}
	}
}

func TestTokenCursorRoundTrips(t *testing.T) {
	for _, c := range []TokenCursor{{Token: "eyJrIjoxfQ==", Offset: 25}, {Token: "page-2"}, {Offset: 7}} {
		got, err := DecodeTokenCursor(c.Encode())
		if err != nil || got != c {
			t.Errorf("round trip of %+v = %+v, %v", c, got, err)
		}
	}
	if (TokenCursor{}).Encode() != "" {
		t.Error("the start of a listing must encode to an empty cursor")
	}
	if got, err := DecodeTokenCursor("50"); err != nil || got != (TokenCursor{Offset: 50}) {
		t.Errorf("a numeric grid cursor = %+v, %v", got, err)
	}
	for _, raw := range []string{"-3", "!!", "bm90IGpzb24", TokenCursor{Offset: 1}.Encode()[:3] + "*"} {
		if _, err := DecodeTokenCursor(raw); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("DecodeTokenCursor(%q) = %v, want ErrInvalidCursor", raw, err)
		}
	}
}

func TestScanBudget(t *testing.T) {
	cases := map[string]int{
		"/x":                     1000,
		"/x?cursor=990&limit=50": 1041,
		"/x?cursor=bogus":        1000,
		"/x?limit=nope":          1000,
	}
	for url, want := range cases {
		if got := ScanBudget(queryRC(url), 1000); got != want {
			t.Errorf("ScanBudget(%s) = %d, want %d", url, got, want)
		}
	}
}
