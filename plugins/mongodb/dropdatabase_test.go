package mongodb

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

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

func TestTheConsoleNeverDropsASystemDatabase(t *testing.T) {
	for _, name := range []string{"admin", "config", "local"} {
		for _, key := range []string{"dropDatabase", "dropdatabase"} {
			cmd := shellCommand{command: bson.D{{Key: key, Value: 1}}}
			if err := refuseSystemDrop(name, cmd); !errors.Is(err, plugin.ErrForbidden) {
				t.Fatalf("%s on %s: %v", key, name, err)
			}
		}
	}
	if err := refuseSystemDrop("shop", shellCommand{command: bson.D{{Key: "dropDatabase", Value: 1}}}); err != nil {
		t.Fatalf("a user database may still be dropped from the console: %v", err)
	}
	if err := refuseSystemDrop("admin", shellCommand{command: bson.D{{Key: "ping", Value: 1}}}); err != nil {
		t.Fatalf("other commands on admin are untouched: %v", err)
	}
}
