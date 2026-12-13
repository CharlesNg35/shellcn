package models_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
)

func TestPluginStorageScopeLengthIsLimited(t *testing.T) {
	item := models.PluginStorageItem{Collection: "c", Plugin: "p", ConnectionID: "x", OwnerID: "o"}
	item.ItemKey = strings.Repeat("k", models.MaxPluginStorageScopeLength)
	if err := item.Validate(); err != nil {
		t.Fatalf("a key at the limit must be accepted: %v", err)
	}
	item.ItemKey += "k"
	if err := item.Validate(); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("over-long key: want invalid input, got %v", err)
	}
	item.ItemKey = "k"
	item.Collection = strings.Repeat("c", models.MaxPluginStorageScopeLength+1)
	if err := item.Validate(); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("over-long collection: want invalid input, got %v", err)
	}
}
