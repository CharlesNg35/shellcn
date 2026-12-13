package kubernetes

import (
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestEventsWarningsOnlyFiltersOnTheAPIServer(t *testing.T) {
	var mu sync.Mutex
	var selectors []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/events", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		selectors = append(selectors, r.URL.Query().Get("fieldSelector"))
		mu.Unlock()
		writeJSON(w, obj{"apiVersion": "v1", "kind": "EventList", "items": []any{}})
	})
	sess := connectTo(t, mux)

	if _, err := ListResource(rc(sess, map[string]string{"kind": "event", "namespace": "default", "type": "Warning"})); err != nil {
		t.Fatalf("list warnings: %v", err)
	}
	if _, err := ListResource(rc(sess, map[string]string{"kind": "event", "namespace": "default"})); err != nil {
		t.Fatalf("list all: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(selectors) != 2 || selectors[0] != "type=Warning" || selectors[1] != "" {
		t.Fatalf("field selectors = %q, want [type=Warning \"\"]", selectors)
	}
}

func TestEventsWarningsOnlyAcceptsOnlyItsDeclaredValue(t *testing.T) {
	k := kind{name: "event", selectors: map[string]fieldFilter{"type": {Field: "type", Values: []string{"Warning"}}}}
	for _, v := range []string{"Normal", "warning", "Warning,involvedObject.name=x", "Warning!=", "a b"} {
		_, err := controlSelector(rc(nil, map[string]string{"type": v}), k)
		if !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("type=%q: err = %v, want ErrInvalidInput", v, err)
		}
	}
	for v, want := range map[string]string{"": "", "Warning": "type=Warning"} {
		got, err := controlSelector(rc(nil, map[string]string{"type": v}), k)
		if err != nil || got != want {
			t.Errorf("type=%q: selector %q, %v; want %q", v, got, err, want)
		}
	}
}

func TestEventsListAnswersBadRequestForAnUndeclaredType(t *testing.T) {
	sess := connectTo(t, http.NewServeMux())
	_, err := ListResource(rc(sess, map[string]string{"kind": "event", "namespace": "default", "type": "Normal"}))
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput (400)", err)
	}
}

func TestEventsDeclareAWarningsOnlyToggle(t *testing.T) {
	for _, k := range kinds {
		if k.name != "event" {
			continue
		}
		rt := resourceType(k)
		if len(rt.Controls) != 1 || rt.Controls[0].Param != "type" || rt.Controls[0].On != "Warning" {
			t.Fatalf("event controls = %+v", rt.Controls)
		}
		return
	}
	t.Fatal("no event kind")
}
