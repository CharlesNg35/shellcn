package plugin

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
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

func TestAuditPreviewRecordsRequestedDoneAndSkippedWithinBounds(t *testing.T) {
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	ids := make([]string, previewAuditItems+5)
	for i := range ids {
		ids[i] = "id" + strconv.Itoa(i)
	}
	AuditPreview(rc, ids, PreviewOutcome{
		Skipped: []PreviewSkip{{ID: "v2", Name: "data", Reason: "now in use"}, {ID: "v3", Reason: "no longer exists"}},
	})
	got := rc.AuditDetails()
	if !strings.HasPrefix(got["requested"], "55: id0, id1") || !strings.HasSuffix(got["requested"], "id49 … and 5 more") {
		t.Fatalf("requested not bounded to 50 items: %q", got["requested"])
	}
	if got["done"] != "0" || got["skipped"] != "2: data (now in use), v3 (no longer exists)" {
		t.Fatalf("detail = %v", got)
	}
}

func TestAuditPreviewKeepsLongListsWholeUnderTheValueCap(t *testing.T) {
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	ids := make([]string, 40)
	for i := range ids {
		ids[i] = fmt.Sprintf("%064d", i)
	}
	AuditPreview(rc, ids, PreviewOutcome{})
	got := rc.AuditDetails()["requested"]
	if n := utf8.RuneCountInString(got); n > AuditDetailMaxValue {
		t.Fatalf("value is %d runes, over the %d cap", n, AuditDetailMaxValue)
	}
	tail := regexp.MustCompile(`, (\d{64}) … and (\d+) more$`).FindStringSubmatch(got)
	if tail == nil {
		t.Fatalf("list cut mid-item or without its tail: …%q", got[len(got)-90:])
	}
	if shown, _ := strconv.Atoi(tail[1]); shown+1+atoi(t, tail[2]) != len(ids) {
		t.Fatalf("shown and remaining do not add up: %v", tail[1:])
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
