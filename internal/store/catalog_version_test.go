package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

func TestCatalogVersionMovesOnEveryCatalogWrite(t *testing.T) {
	for _, f := range factories() {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			s := f.open(t)
			if err := s.Users.Create(ctx, &models.User{ID: "u1", Username: "u1"}, ""); err != nil {
				t.Fatal(err)
			}
			if err := s.Users.Create(ctx, &models.User{ID: "u2", Username: "u2"}, ""); err != nil {
				t.Fatal(err)
			}

			read := func(user string) store.CatalogVersions {
				t.Helper()
				v, err := s.CatalogVersions.Get(ctx, user)
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			global := func(name string, write func() error) {
				t.Helper()
				before := read("u1")
				if err := write(); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if after := read("u1"); after.Global == before.Global {
					t.Errorf("%s did not move the global catalog version", name)
				}
			}
			own := func(name string, write func() error) {
				t.Helper()
				before, other := read("u1"), read("u2")
				if err := write(); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if after := read("u1"); after.User == before.User {
					t.Errorf("%s did not move u1's catalog version", name)
				}
				if after := read("u2"); after != other {
					t.Errorf("%s moved u2's catalog version", name)
				}
			}

			conn := &models.Connection{ID: "c1", Name: "one", Protocol: "ssh", OwnerID: "u1", Transport: "direct"}
			global("connection create", func() error { return s.Connections.Create(ctx, conn) })
			conn.Name = "renamed"
			global("connection update", func() error { return s.Connections.Update(ctx, conn) })
			grant := &models.Grant{ID: "g1", ConnectionID: "c1", SubjectID: "u2", Access: models.AccessView}
			global("grant create", func() error { return s.Grants.Create(ctx, grant) })
			global("grant delete", func() error { return s.Grants.Delete(ctx, "g1") })
			global("grants of a connection deleted", func() error { return s.Grants.DeleteByConnection(ctx, "c1") })
			u2, _ := s.Users.GetByID(ctx, "u2")
			u2.DisplayName = "Two"
			global("user update", func() error { return s.Users.Update(ctx, &u2) })
			global("policy create", func() error {
				return s.Policies.Create(ctx, &models.PolicyRule{ID: "p1", Role: models.RoleViewer, Permission: "x.read", Risk: "safe"})
			})
			global("protocol setting", func() error {
				return s.ProtocolSettings.Set(ctx, &models.ProtocolSetting{Protocol: "ssh", Availability: models.ProtocolDisabled})
			})

			folder := &models.ConnectionFolder{ID: "f1", UserID: "u1", Name: "Prod"}
			own("folder create", func() error { return s.ConnectionFolders.Create(ctx, folder) })
			folder.Name = "Production"
			own("folder update", func() error { return s.ConnectionFolders.Update(ctx, folder) })
			own("placement", func() error {
				return s.ConnectionPlacements.Set(ctx, &models.ConnectionPlacement{UserID: "u1", ConnectionID: "c1", FolderID: "f1"})
			})
			own("folder cleared", func() error { return s.ConnectionPlacements.ClearFolder(ctx, "u1", "f1") })
			own("favourite set", func() error { return s.ConnectionPlacements.SetFavorite(ctx, "u1", "c1", true) })
			own("health recorded", func() error {
				_, err := s.ConnectionPlacements.SetHealth(ctx, "u1", "c1", store.HealthRecord{Health: "down", Cause: "refused", Plugin: "ssh@1", At: time.Now(), SessionStart: time.Now()})
				return err
			})
			own("folder delete", func() error { return s.ConnectionFolders.Delete(ctx, "f1") })

			global("connection delete", func() error { return s.Connections.Delete(ctx, "c1") })

			before := read("u1")
			if _, err := s.Connections.ListByOwner(ctx, "u1"); err != nil {
				t.Fatal(err)
			}
			if after := read("u1"); after != before {
				t.Error("a read moved the catalog version")
			}
		})
	}
}
