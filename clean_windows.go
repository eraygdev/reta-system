//go:build windows

package system

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsChromeCloseDelay = 1 * time.Second

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

// WindowsDiskStats computes drive metrics using GetDiskFreeSpaceEx.
func WindowsDiskStats(path string) (usedGB, availGB float64, availKB, totalKB uint64, pctUsed float64) {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	var freeBytes, totalBytes, availBytes uint64
	if err := windows.GetDiskFreeSpaceEx(p16, &freeBytes, &totalBytes, &availBytes); err != nil || totalBytes == 0 {
		return
	}
	usedBytes := totalBytes - availBytes
	totalKB = totalBytes / bytesPerKB
	availKB = freeBytes / bytesPerKB
	usedGB = float64(usedBytes) / bytesPerGB
	availGB = float64(freeBytes) / bytesPerGB
	pctUsed = (float64(usedBytes) / float64(totalBytes)) * 100
	return
}

// WindowsMemStats calculates RAM usage using GlobalMemoryStatusEx.
func WindowsMemStats() (usedMB, availMB int64) {
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	proc := k32.NewProc("GlobalMemoryStatusEx")
	if err := proc.Find(); err != nil {
		return 0, 0
	}
	var ms memoryStatusEx
	ms.dwLength = uint32(unsafe.Sizeof(ms))
	ret, _, _ := syscall.SyscallN(proc.Addr(), uintptr(unsafe.Pointer(&ms)))
	if ret == 0 {
		return 0, 0
	}
	availMB = int64(ms.ullAvailPhys / bytesPerMB)
	usedMB = int64((ms.ullTotalPhys - ms.ullAvailPhys) / bytesPerMB)
	return usedMB, availMB
}

func cleanWindowsChromeCache(localAppData string, deps Deps) {
	c := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s── Google Chrome Cache ──%s\n", c.Yellow, c.Reset)
	deps.NotifyDim(deps.Stdout, "Note: Running Chrome instances will be terminated.")
	if !deps.ConfirmYes(deps.Stdout, "  Clean Google Chrome cache? [y/N] ") || localAppData == "" {
		fmt.Fprintln(deps.Stdout, "")
		deps.NotifyDim(deps.Stdout, "Chrome cache cleanup skipped.")
		return
	}
	fmt.Fprintln(deps.Stdout, "")
	if out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq chrome.exe", "/FO", "CSV", "/NH").Output(); err == nil && strings.Contains(strings.ToLower(string(out)), "chrome.exe") {
		if killErr := exec.Command("taskkill", "/F", "/IM", "chrome.exe").Run(); killErr != nil {
			deps.NotifyWarn(deps.Stdout, fmt.Sprintf("terminating Chrome: %v", killErr))
		}
		time.Sleep(windowsChromeCloseDelay)
	}
	chromeData := filepath.Join(localAppData, "Google", "Chrome", "User Data")
	profiles, globErr := filepath.Glob(filepath.Join(chromeData, "Profile *"))
	if globErr != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("listing Chrome profiles: %v", globErr))
	}
	profiles = append([]string{filepath.Join(chromeData, "Default")}, profiles...)
	for _, prof := range profiles {
		if info, err := os.Stat(prof); err == nil && info.IsDir() {
			warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Cache")), deps)
			warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Code Cache")), deps)
			warnCleanupErr(RemoveDirContents(filepath.Join(prof, "GPUCache")), deps)
		}
	}
	deps.NotifyOK(deps.Stdout, "Chrome cache cleared")
}

func runPlatformClean(deps Deps) error {
	c := deps.Colors()
	home, err := deps.HomeDir()
	if err != nil {
		return wrapErr(1, err, "resolving home directory")
	}
	if home == "" {
		return exitErr(1, "home directory path is empty")
	}
	localAppData := os.Getenv("LOCALAPPDATA")
	fmt.Fprintln(deps.Stdout, "reta clean")
	fmt.Fprintln(deps.Stdout, "")

	usedBefore, availBefore, beforeAvailKB, totalKB, pctBefore := WindowsDiskStats(home)
	memUsedBefore, memAvailBefore := WindowsMemStats()

	fmt.Fprintf(deps.Stdout, "  %sBefore Cleanup:%s\n", c.Bold, c.Reset)
	fmt.Fprintf(deps.Stdout, "    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", usedBefore, availBefore, pctBefore)
	fmt.Fprintf(deps.Stdout, "    RAM:          Used: %dMi / Available: %dMi\n", memUsedBefore, memAvailBefore)
	fmt.Fprintln(deps.Stdout, "")

	fmt.Fprintf(deps.Stdout, "  %s── Safe Cleanup ──%s\n", c.Yellow, c.Reset)

	fmt.Fprintln(deps.Stdout, "  [1/4] Purging pip cache...")
	pipLocal := ""
	if localAppData != "" {
		pipLocal = filepath.Join(localAppData, "pip", "cache")
	}
	warnCleanupErr(PurgePipCache(pipLocal, filepath.Join(home, ".cache", "pip")), deps)
	deps.NotifyOK(deps.Stdout, "pip cache cleared")

	fmt.Fprintln(deps.Stdout, "  [2/4] Removing Python cache files...")
	warnCleanupErr(CleanPythonCaches(home), deps)
	deps.NotifyOK(deps.Stdout, "Python caches removed")

	fmt.Fprintln(deps.Stdout, "  [3/4] Cleaning temporary files...")
	if tmpDir := os.TempDir(); tmpDir != "" {
		warnCleanupErr(RemoveDirContents(tmpDir), deps)
	}
	deps.NotifyOK(deps.Stdout, "Temp folder cleaned")

	fmt.Fprintln(deps.Stdout, "  [4/4] Cleaning developer caches...")
	warnCleanupErr(RemoveCachePath(filepath.Join(home, ".cache", "pre-commit")), deps)
	if localAppData != "" {
		warnCleanupErr(RemoveCachePath(filepath.Join(localAppData, "go-build")), deps)
	}
	deps.NotifyOK(deps.Stdout, "Developer caches cleared")
	fmt.Fprintln(deps.Stdout, "")

	cleanWindowsChromeCache(localAppData, deps)
	fmt.Fprintln(deps.Stdout, "")

	usedAfter, availAfter, afterAvailKB, _, pctAfter := WindowsDiskStats(home)
	memUsedAfter, memAvailAfter := WindowsMemStats()
	freedKB := int64(afterAvailKB) - int64(beforeAvailKB)

	fmt.Fprintf(deps.Stdout, "  %sAfter Cleanup:%s\n", c.Bold, c.Reset)
	fmt.Fprintf(deps.Stdout, "    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", usedAfter, availAfter, pctAfter)
	fmt.Fprintf(deps.Stdout, "    RAM:          Used: %dMi / Available: %dMi (Delta: %+d Mi)\n", memUsedAfter, memAvailAfter, memAvailAfter-memAvailBefore)
	fmt.Fprintln(deps.Stdout, "")
	if freedKB > 0 && totalKB > 0 {
		pct := (float64(freedKB) / float64(totalKB)) * PercentMultiplier
		fmt.Fprintf(deps.Stdout, "    • Disk Space Freed : %s%.1f MB%s (%.2f%%)\n\n", c.Green, float64(freedKB)/bytesPerKB, c.Reset, pct)
	} else {
		fmt.Fprint(deps.Stdout, "    • Disk Space Freed : 0 B (No net change)\n\n")
	}

	deps.NotifyOK(deps.Stdout, "System cleanup completed.")
	deps.NextSteps(deps.Stdout, []string{"reta doctor      Verify system health"})
	return nil
}
