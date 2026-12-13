package plugin

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestPreviewIDsReadsTheListedIDsOnly(t *testing.T) {
	read := func(body string) ([]string, error) {
		return PreviewIDs(NewRequestContext(context.Background(), User{}, nil, nil, nil, []byte(body)))
	}
	got, err := read(`{"ids":["a","b","a"]}`)
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("ids = %v, %v; want [a b]", got, err)
	}
	for _, body := range []string{``, `{}`, `{"ids":[]}`, `{"ids":[""]}`, `{"ids":"a"}`, `{"ids":["a"],"all":true}`} {
		if _, err := read(body); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("body %q: err = %v, want invalid input", body, err)
		}
	}
	many := make([]byte, 0, 8*(MaxPreviewIDs+1))
	many = append(many, `{"ids":[`...)
	for i := 0; i <= MaxPreviewIDs; i++ {
		if i > 0 {
			many = append(many, ',')
		}
		many = append(many, '"', 'x', byte('0'+i%10), byte('0'+i/10%10), byte('0'+i/100%10), byte('0'+i/1000%10), '"')
	}
	many = append(many, "]}"...)
	if _, err := read(string(many)); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("over the cap: err = %v, want invalid input", err)
	}
}
