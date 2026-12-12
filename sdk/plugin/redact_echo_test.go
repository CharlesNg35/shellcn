package plugin

import "testing"

func TestEchoesRedactedValue(t *testing.T) {
	keys := RedactedKeys([]Route{{Redact: []string{"token"}}, {Redact: []string{"nics.psk"}}})
	cases := map[string]struct {
		body string
		want bool
	}{
		"masked top-level":  {`{"token":"********"}`, true},
		"masked in list":    {`{"nics":[{"psk":"x"},{"psk":"********"}]}`, true},
		"masked page item":  {`{"items":[{"token":"********"}]}`, true},
		"real value":        {`{"token":"s3cret"}`, false},
		"mask elsewhere":    {`{"note":"********"}`, false},
		"not json":          {`token=********`, false},
		"no redacted paths": {``, false},
	}
	for name, tc := range cases {
		if got := EchoesRedactedValue([]byte(tc.body), keys); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
