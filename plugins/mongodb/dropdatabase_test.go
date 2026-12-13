package mongodb

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestDropDatabaseIsCriticalAndSparesSystemDatabases(t *testing.T) {
	var route plugin.Route
	for _, r := range routes() {
		if r.ID == "mongodb.database.drop" {
			route = r
		}
	}
	if route.Risk != plugin.RiskDestructive || !route.Critical || route.Method != plugin.MethodDelete || route.AuditEvent == "" {
		t.Fatalf("drop database must be a critical, audited DELETE: %+v", route)
	}
	for _, name := range []string{"admin", "config", "local"} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, map[string]string{"database": name}, nil, nil)
		if _, err := dropDatabase(rc); !errors.Is(err, plugin.ErrForbidden) {
			t.Fatalf("dropping %s: %v", name, err)
		}
	}
	var action plugin.Action
	for _, a := range actions() {
		if a.ID == "mongodb.database.drop" {
			action = a
		}
	}
	if !action.Confirm || action.ConfirmPhrase == "" || action.EnabledWhen == nil {
		t.Fatalf("drop database must ask for the typed name and stay off system databases: %+v", action)
	}
}
