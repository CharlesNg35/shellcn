package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/config"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

func TestBootstrapAdminUsesConfig(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	if err := bootstrapAdmin(ctx, logger, st, config.BootstrapConfig{
		AdminUsername: "root",
		AdminPassword: "initial-secret",
	}); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	user, err := st.Users.GetByUsername(ctx, "root")
	if err != nil {
		t.Fatalf("admin user: %v", err)
	}
	if !user.Protected || !user.HasRole(models.RoleAdmin) {
		t.Fatalf("admin flags: %+v", user)
	}
	if _, err := auth.NewLocalAuthenticator(st.Users).Authenticate(ctx, "root", "initial-secret"); err != nil {
		t.Fatalf("configured admin password should authenticate: %v", err)
	}
}

func TestBootstrapAdminRejectsWeakConfiguredPassword(t *testing.T) {
	err := bootstrapAdmin(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), store.NewMemory(), config.BootstrapConfig{
		AdminUsername: "admin",
		AdminPassword: "short",
	})
	if err == nil {
		t.Fatal("weak configured bootstrap password should fail")
	}
}

func TestMetricsListenerOnABusyDerivedPortIsSkipped(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := http.NotFoundHandler()

	srv, err := startMetricsListener(logger, config.MetricsListener{Addr: busy.Addr().String(), Auto: true}, handler)
	if err != nil || srv != nil {
		t.Fatalf("a busy derived port must be skipped, not fatal: %v %v", srv, err)
	}
	if _, err := startMetricsListener(logger, config.MetricsListener{Addr: busy.Addr().String()}, handler); err == nil {
		t.Fatal("a busy explicit metrics_addr must fail startup")
	}
}
