//go:build linux || darwin

package system

import (
	"syscall"
	"time"
)

const (
	kbPerGB              = 1024 * 1024
	topProcessLinesLimit = 11
	unixChromeCloseDelay = 2 * time.Second
)

// UnixDiskStats calculates disk metrics using statfs.
func UnixDiskStats(path string) (usedGB, availGB float64, availKB, totalKB uint64, pctUsed float64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0, 0, 0, 0, 0
	}
	bsize := uint64(st.Bsize)
	totalBytes := st.Blocks * bsize
	availBytes := st.Bavail * bsize
	usedBytes := (st.Blocks - st.Bfree) * bsize
	totalKB = totalBytes / bytesPerKB
	availKB = availBytes / bytesPerKB
	usedGB = float64(usedBytes) / bytesPerGB
	availGB = float64(availBytes) / bytesPerGB
	pctUsed = (float64(usedBytes) / float64(totalBytes)) * 100
	return
}
