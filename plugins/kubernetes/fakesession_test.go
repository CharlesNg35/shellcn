package kubernetes

import (
	"context"
	"net/url"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// fakeSession backs a Session with client-go's fake typed and dynamic clients,
// both seeded with objs. The typed clientset is returned so tests can read back
// what a route wrote and count the API calls it made.
func fakeSession(t *testing.T, objs ...runtime.Object) (*Session, *kubefake.Clientset, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	cs := kubefake.NewClientset(objs...)
	dyn := dynamicfake.NewSimpleDynamicClient(scheme.Scheme, objs...)
	return &Session{clientset: cs, dyn: dyn}, cs, dyn
}

func callRoute(t *testing.T, s *Session, handle func(*plugin.RequestContext) (any, error), params map[string]string, body []byte) (any, error) {
	t.Helper()
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, params, url.Values{}, body)
	return handle(rc)
}

func pageItems(t *testing.T, out any) []Row {
	t.Helper()
	page, ok := out.(plugin.Page[Row])
	if !ok {
		t.Fatalf("route returned %T, want Page[Row]", out)
	}
	return page.Items
}
