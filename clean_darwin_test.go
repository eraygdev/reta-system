//go:build darwin

package system

import "testing"

func TestDarwinSystemStats(t *testing.T) {
	usedGB, availGB, availKB, totalKB, pctUsed := UnixDiskStats("/")
	if totalKB == 0 || availKB == 0 || availGB <= 0 || usedGB < 0 {
		t.Fatalf("unexpected UnixDiskStats: used=%.2f avail=%.2f availKB=%d totalKB=%d", usedGB, availGB, availKB, totalKB)
	}
	if pctUsed < 0 || pctUsed > 100 {
		t.Fatalf("unexpected pctUsed: %.2f", pctUsed)
	}
}
