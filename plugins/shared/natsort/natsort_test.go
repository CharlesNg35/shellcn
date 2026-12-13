package natsort

import (
	"sort"
	"testing"
)

func TestLessOrdersDigitRunsByValue(t *testing.T) {
	keys := []string{"leaderboard:1317", "leaderboard:15988", "leaderboard:1060", "leaderboard:9", "a", "leaderboard:01", "leaderboard:1"}
	sort.SliceStable(keys, func(i, j int) bool { return Less(keys[i], keys[j]) })
	want := []string{"a", "leaderboard:01", "leaderboard:1", "leaderboard:9", "leaderboard:1060", "leaderboard:1317", "leaderboard:15988"}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("order = %v, want %v", keys, want)
		}
	}
}
