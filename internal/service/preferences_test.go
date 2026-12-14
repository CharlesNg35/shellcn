package service

import (
	"encoding/json"
	"testing"
)

func TestCanonicalNumberIsExact(t *testing.T) {
	for in, want := range map[string]string{
		"1":                          "1",
		"1.0":                        "1",
		"10e-1":                      "1",
		"0.1E1":                      "1",
		"-0":                         "0",
		"0.000":                      "0",
		"1500":                       "1500",
		"1.5e3":                      "1500",
		"-2.50":                      "-2.5",
		"0.000001":                   "0.000001",
		"1e-7":                       "1e-7",
		"12345678901234567890":       "12345678901234567890",
		"12345678901234567890.0":     "12345678901234567890",
		"0.1000000000000000000001":   "0.1000000000000000000001",
		"123456789012345678901234":   "1.23456789012345678901234e23",
		"1e400":                      "1e400",
		"-3.14159265358979323846264": "-3.14159265358979323846264",
	} {
		if got := canonicalNumber(in); got != want {
			t.Errorf("canonicalNumber(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestCanonicalJSONKeepsLargeIntegers(t *testing.T) {
	got, err := canonicalJSON([]byte(`{"b":18446744073709551617,"a":[1.0, 2e0]}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"a":[1,2],"b":18446744073709551617}`; string(got) != want {
		t.Fatalf("canonicalJSON = %s, want %s", got, want)
	}
}

func FuzzCanonicalNumber(f *testing.F) {
	for _, seed := range []string{
		"0", "-0", "1.0", "1e9223372036854775807", "0.1e-9223372036854775808",
		"1e100000", "1e-100001", "123456789012345678901234", "-0.000001e-5",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, lit string) {
		var n json.Number
		if json.Unmarshal([]byte(lit), &n) != nil || string(n) != lit {
			return
		}
		got := canonicalNumber(lit)
		if !json.Valid([]byte(got)) {
			t.Fatalf("canonicalNumber(%q) = %q, not JSON", lit, got)
		}
		if again := canonicalNumber(got); again != got {
			t.Fatalf("not stable: %q -> %q -> %q", lit, got, again)
		}
	})
}
