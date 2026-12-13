package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestUserServiceCreateValidatesPassword(t *testing.T) {
	svc := service.NewUserService(store.NewMemory().Users)
	if _, err := svc.Create(context.Background(), service.NewUserInput{
		Username: "alice",
		Password: "short",
	}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("weak password: want invalid input, got %v", err)
	}
}

func TestUserServiceCreateLimitsTheUsernameLength(t *testing.T) {
	svc := service.NewUserService(store.NewMemory().Users)
	ctx := context.Background()
	if _, err := svc.Create(ctx, service.NewUserInput{
		Username: strings.Repeat("é", models.MaxUsernameLength),
		Password: "s3cret-password",
	}); err != nil {
		t.Fatalf("a username at the limit must be accepted, counted in characters: %v", err)
	}
	if _, err := svc.Create(ctx, service.NewUserInput{
		Username: strings.Repeat("u", models.MaxUsernameLength+1),
		Password: "s3cret-password",
	}); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("over-long username: want invalid input, got %v", err)
	}
}
