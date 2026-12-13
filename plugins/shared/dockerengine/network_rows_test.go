package dockerengine

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/network"
)

func TestNetworkRowsFormatCreatedAtAsRFC3339(t *testing.T) {
	created := time.Date(2026, 3, 4, 5, 6, 7, 890, time.FixedZone("CET", 3600))
	rows := NetworkRows([]network.Summary{
		{Network: network.Network{ID: "n1", Name: "app", Created: created}},
		{Network: network.Network{ID: "n2", Name: "none"}},
	})
	if got := rows[0]["createdAt"]; got != "2026-03-04T04:06:07Z" {
		t.Errorf("createdAt = %v, want RFC3339 in UTC", got)
	}
	if got := rows[1]["createdAt"]; got != "" {
		t.Errorf("unknown creation time = %v, want empty", got)
	}
}
