//go:build windows

package system

import "testing"

func TestWindowsSystemStats(t *testing.T) {
	usedGB, availGB, availKB, totalKB, pctUsed := WindowsDiskStats(t.TempDir())
	if totalKB == 0 || availKB == 0 || availGB <= 0 || usedGB < 0 {
		t.Fatalf("unexpected WindowsDiskStats: used=%.2f avail=%.2f availKB=%d totalKB=%d", usedGB, availGB, availKB, totalKB)
	}
	if pctUsed < 0 || pctUsed > 100 {
		t.Fatalf("unexpected pctUsed: %.2f", pctUsed)
	}

	usedMB, availMB := WindowsMemStats()
	if availMB <= 0 || usedMB < 0 {
		t.Fatalf("unexpected WindowsMemStats: used=%d avail=%d", usedMB, availMB)
	}
}
