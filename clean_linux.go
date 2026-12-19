//go:build linux

package system

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const minSnapListFields = 6

type linuxSnapshot struct {
	rootUsedGB  float64
	rootAvailGB float64
	rootAvailKB uint64
	rootTotalKB uint64
	rootPctUsed float64
	homeUsedGB  float64
	homeAvailGB float64
	homeAvailKB uint64
	homeTotalKB uint64
	homePctUsed float64
	memUsedMB   int64
	memFreeMB   int64
	memAvailMB  int64
}

func sameDevice(a, b string) bool {
	var sa, sb syscall.Stat_t
	if syscall.Stat(a, &sa) != nil || syscall.Stat(b, &sb) != nil {
		return true
	}
	return sa.Dev == sb.Dev
}

// LinuxMemStats reads /proc/meminfo metrics.
func LinuxMemStats() (usedMB, freeMB, availMB, swapUsedMB int64) {
	memBytes, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	vals := make(map[string]int64)
	for _, line := range strings.Split(string(memBytes), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			key := strings.TrimSuffix(fields[0], ":")
			if n, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				vals[key] = n
			}
		}
	}
	totalKB := vals["MemTotal"]
	freeKB := vals["MemFree"]
	availKB := vals["MemAvailable"]
	swapTotal := vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	usedMB = (totalKB - availKB) / bytesPerKB
	freeMB = freeKB / bytesPerKB
	availMB = availKB / bytesPerKB
	swapUsedMB = (swapTotal - swapFree) / bytesPerKB
	return
}

func captureLinuxSnapshot(home string, isSameFS bool) linuxSnapshot {
	var snap linuxSnapshot
	snap.rootUsedGB, snap.rootAvailGB, snap.rootAvailKB, snap.rootTotalKB, snap.rootPctUsed = UnixDiskStats("/")
	if !isSameFS {
		snap.homeUsedGB, snap.homeAvailGB, snap.homeAvailKB, snap.homeTotalKB, snap.homePctUsed = UnixDiskStats(home)
	}
	snap.memUsedMB, snap.memFreeMB, snap.memAvailMB, _ = LinuxMemStats()
	return snap
}

func printLinuxSnapshot(title string, snap linuxSnapshot, isSameFS bool, deps Deps) {
	c := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s%s%s\n", c.Bold, title, c.Reset)
	fmt.Fprintf(deps.Stdout, "    Disk (/):     Used: %.1fG / Free: %.1fG (%.0f%% used)\n", snap.rootUsedGB, snap.rootAvailGB, snap.rootPctUsed)
	if !isSameFS {
		fmt.Fprintf(deps.Stdout, "    Disk (HOME):  Used: %.1fG / Free: %.1fG (%.0f%% used)\n", snap.homeUsedGB, snap.homeAvailGB, snap.homePctUsed)
	}
	fmt.Fprintf(deps.Stdout, "    RAM:          Used: %dMi / Free: %dMi (Available: %dMi)\n", snap.memUsedMB, snap.memFreeMB, snap.memAvailMB)
	fmt.Fprintln(deps.Stdout, "")
}

func acquireSudoAccess(deps Deps) bool {
	deps.NotifyDim(deps.Stdout, "Requesting administrative privileges...")
	sudoCmd := exec.Command("sudo", "-v")
	sudoCmd.Stdin = os.Stdin
	sudoCmd.Stdout = deps.Stdout
	sudoCmd.Stderr = deps.Stderr
	if sudoCmd.Run() == nil {
		return true
	}
	deps.NotifyWarn(deps.Stdout, "Sudo access unavailable; skipping system-level cleanup steps.")
	return false
}

func cleanAptCache(hasSudo bool, deps Deps) {
	if !hasSudo {
		deps.NotifyDim(deps.Stdout, "apt cleanup skipped.")
		return
	}
	if _, err := exec.LookPath("apt-get"); err != nil {
		deps.NotifyDim(deps.Stdout, "apt cleanup skipped.")
		return
	}
	if err := exec.Command("sudo", "apt-get", "clean").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("apt-get clean failed: %v", err))
	}
	if err := exec.Command("sudo", "apt-get", "autoclean").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("apt-get autoclean failed: %v", err))
	}
	deps.NotifyOK(deps.Stdout, "apt cache cleaned")
	if !deps.ConfirmYes(deps.Stdout, "    Remove unused apt dependencies (autoremove)? [y/N] ") {
		deps.NotifyDim(deps.Stdout, "apt autoremove skipped.")
		return
	}
	if err := exec.Command("sudo", "apt-get", "autoremove", "-y").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("apt-get autoremove failed: %v", err))
		return
	}
	deps.NotifyOK(deps.Stdout, "Unused apt packages removed")
}

func cleanTrashDir(trashDir string, deps Deps) {
	entries, err := os.ReadDir(trashDir)
	if err != nil || len(entries) == 0 {
		deps.NotifyDim(deps.Stdout, "Trash is already empty.")
		return
	}
	if !deps.ConfirmYes(deps.Stdout, "    Empty user trash bin permanently? [y/N] ") {
		deps.NotifyDim(deps.Stdout, "Trash cleanup skipped.")
		return
	}
	warnCleanupErr(RemoveDirContents(trashDir), deps)
	deps.NotifyOK(deps.Stdout, "Trash emptied")
}

func vacuumJournalLogs(hasSudo bool, deps Deps) {
	if !hasSudo {
		deps.NotifyDim(deps.Stdout, "Journal cleanup skipped.")
		return
	}
	if _, err := exec.LookPath("journalctl"); err != nil {
		deps.NotifyDim(deps.Stdout, "Journal cleanup skipped.")
		return
	}
	if err := exec.Command("sudo", "journalctl", "--vacuum-time=3d").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("journalctl vacuum failed: %v", err))
		return
	}
	deps.NotifyOK(deps.Stdout, "Journal logs trimmed")
}

func cleanDisabledSnaps(hasSudo bool, deps Deps) {
	if !hasSudo {
		deps.NotifyDim(deps.Stdout, "Snap cleanup skipped.")
		return
	}
	if _, err := exec.LookPath("snap"); err != nil {
		deps.NotifyDim(deps.Stdout, "Snap cleanup skipped.")
		return
	}
	out, err := exec.Command("snap", "list", "--all").Output()
	if err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("listing snaps failed: %v", err))
		return
	}
	hasErr := false
	for i, line := range strings.Split(string(out), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < minSnapListFields {
			continue
		}
		notes := fields[len(fields)-1]
		isDisabled := false
		for _, tag := range strings.Split(notes, ",") {
			if tag == "disabled" {
				isDisabled = true
				break
			}
		}
		if !isDisabled {
			continue
		}
		if rmErr := exec.Command("sudo", "snap", "remove", fields[0], "--revision="+fields[2]).Run(); rmErr != nil {
			deps.NotifyWarn(deps.Stdout, fmt.Sprintf("removing snap %s rev %s: %v", fields[0], fields[2], rmErr))
			hasErr = true
		}
	}
	if !hasErr {
		deps.NotifyOK(deps.Stdout, "Old snap revisions removed")
	}
}

func runHeavyLinuxCleanup(hasSudo bool, deps Deps) {
	if !hasSudo {
		return
	}
	c := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s── Heavy Operations (Optional) ──%s\n", c.Yellow, c.Reset)
	deps.NotifyDim(deps.Stdout, "Actions: Drop kernel page cache, Reset swap space")
	if !deps.ConfirmYes(deps.Stdout, "  Perform heavy operations? [y/N] ") {
		fmt.Fprintln(deps.Stdout, "")
		deps.NotifyDim(deps.Stdout, "Heavy operations skipped.")
		fmt.Fprintln(deps.Stdout, "")
		return
	}

	fmt.Fprintln(deps.Stdout, "")
	fmt.Fprintln(deps.Stdout, "  Dropping kernel page cache...")
	if err := exec.Command("sudo", "sh", "-c", "echo 3 > /proc/sys/vm/drop_caches").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("drop_caches failed: %v", err))
	} else {
		deps.NotifyOK(deps.Stdout, "Kernel cache dropped")
	}

	fmt.Fprintln(deps.Stdout, "  Resetting swap space...")
	_, _, availRAM, usedSwap := LinuxMemStats()
	if availRAM <= usedSwap {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("Available RAM (%d MB) < Used Swap (%d MB)", availRAM, usedSwap))
		deps.NotifyWarn(deps.Stdout, "Skipped swap reset to prevent potential OOM risks.")
		fmt.Fprintln(deps.Stdout, "")
		return
	}
	if err := exec.Command("sudo", "swapoff", "-a").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("swapoff failed: %v", err))
	} else if err := exec.Command("sudo", "swapon", "-a").Run(); err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("swapon failed: %v", err))
	} else {
		deps.NotifyOK(deps.Stdout, "Swap space reset successfully")
	}
	fmt.Fprintln(deps.Stdout, "")
}

func cleanLinuxChromeCache(home string, deps Deps) {
	c := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s── Google Chrome Cache ──%s\n", c.Yellow, c.Reset)
	deps.NotifyDim(deps.Stdout, "Note: Running Chrome instances will be terminated.")
	if !deps.ConfirmYes(deps.Stdout, "  Clean Google Chrome cache? [y/N] ") {
		fmt.Fprintln(deps.Stdout, "")
		deps.NotifyDim(deps.Stdout, "Chrome cache cleanup skipped.")
		fmt.Fprintln(deps.Stdout, "")
		return
	}

	fmt.Fprintln(deps.Stdout, "")
	fmt.Fprintln(deps.Stdout, "  Closing Chrome and clearing caches...")
	if exec.Command("pgrep", "-x", "chrome").Run() == nil {
		if err := exec.Command("pkill", "-x", "chrome").Run(); err != nil {
			deps.NotifyWarn(deps.Stdout, fmt.Sprintf("terminating Chrome: %v", err))
		}
		time.Sleep(unixChromeCloseDelay)
	}
	warnCleanupErr(RemoveDirContents(filepath.Join(home, ".cache", "google-chrome")), deps)
	chromeCfg := filepath.Join(home, ".config", "google-chrome")
	profiles, globErr := filepath.Glob(filepath.Join(chromeCfg, "Profile *"))
	if globErr != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("listing Chrome profiles: %v", globErr))
	}
	profiles = append([]string{filepath.Join(chromeCfg, "Default")}, profiles...)
	for _, prof := range profiles {
		info, err := os.Stat(prof)
		if err != nil || !info.IsDir() {
			continue
		}
		warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Cache")), deps)
		warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Code Cache")), deps)
		warnCleanupErr(RemoveDirContents(filepath.Join(prof, "GPUCache")), deps)
		warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Service Worker", "CacheStorage")), deps)
		warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Service Worker", "ScriptCache")), deps)
	}
	deps.NotifyOK(deps.Stdout, "Chrome cache cleared")
	fmt.Fprintln(deps.Stdout, "")
}

func printTopMemoryProcesses(deps Deps) {
	c := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s── Top 10 Memory Consuming Processes ──%s\n", c.Yellow, c.Reset)
	out, err := exec.Command("ps", "aux", "--sort=-%mem").Output()
	if err != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("listing processes failed: %v", err))
		fmt.Fprintln(deps.Stdout, "")
		return
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := 0; i < len(lines) && i < topProcessLinesLimit; i++ {
		fmt.Fprintf(deps.Stdout, "    %s\n", lines[i])
	}
	fmt.Fprintln(deps.Stdout, "")
}

func printSummaryBox(freedKB, totalKB, ramFreedMB int64, deps Deps) {
	c := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s┌────────────────────────────────────────┐%s\n", c.Bold, c.Reset)
	fmt.Fprintf(deps.Stdout, "  %s│           CLEANUP SUMMARY              │%s\n", c.Bold, c.Reset)
	fmt.Fprintf(deps.Stdout, "  %s└────────────────────────────────────────┘%s\n", c.Bold, c.Reset)

	if freedKB > 0 {
		var freedStr string
		if freedKB >= kbPerGB {
			freedStr = fmt.Sprintf("%.2f GB", float64(freedKB)/kbPerGB)
		} else if freedKB >= bytesPerKB {
			freedStr = fmt.Sprintf("%.1f MB", float64(freedKB)/bytesPerKB)
		} else {
			freedStr = fmt.Sprintf("%d KB", freedKB)
		}
		pct := 0.0
		if totalKB > 0 {
			pct = (float64(freedKB) / float64(totalKB)) * PercentMultiplier
		}
		fmt.Fprintf(deps.Stdout, "    • Disk Space Freed : %s%s%s (%.2f%% of monitored partition(s))\n", c.Green, freedStr, c.Reset, pct)
	} else {
		fmt.Fprintln(deps.Stdout, "    • Disk Space Freed : 0 B (No net change)")
	}

	if ramFreedMB > 0 {
		fmt.Fprintf(deps.Stdout, "    • RAM Available Gain : %s+%d MB%s\n", c.Green, ramFreedMB, c.Reset)
	} else if ramFreedMB < 0 {
		fmt.Fprintf(deps.Stdout, "    • RAM Available Gain : %s%d MB%s\n", c.Yellow, ramFreedMB, c.Reset)
	} else {
		fmt.Fprintln(deps.Stdout, "    • RAM Available Gain : 0 MB")
	}
	fmt.Fprintln(deps.Stdout, "")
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
	fmt.Fprintln(deps.Stdout, "reta clean")
	fmt.Fprintln(deps.Stdout, "")

	hasSudo := acquireSudoAccess(deps)
	fmt.Fprintln(deps.Stdout, "")

	isSameFS := sameDevice("/", home)
	before := captureLinuxSnapshot(home, isSameFS)
	printLinuxSnapshot("Before Cleanup:", before, isSameFS, deps)

	fmt.Fprintf(deps.Stdout, "  %s── Safe Cleanup ──%s\n", c.Yellow, c.Reset)
	fmt.Fprintln(deps.Stdout, "  [1/9] Purging pip cache...")
	warnCleanupErr(PurgePipCache(filepath.Join(home, ".cache", "pip")), deps)
	deps.NotifyOK(deps.Stdout, "pip cache cleared")

	fmt.Fprintln(deps.Stdout, "  [2/9] Cleaning apt package cache...")
	cleanAptCache(hasSudo, deps)

	fmt.Fprintln(deps.Stdout, "  [3/9] Removing Python cache files...")
	warnCleanupErr(CleanPythonCaches(home), deps)
	deps.NotifyOK(deps.Stdout, "Python caches removed")

	fmt.Fprintln(deps.Stdout, "  [4/9] User trash bin...")
	cleanTrashDir(filepath.Join(home, ".local", "share", "Trash"), deps)

	fmt.Fprintln(deps.Stdout, "  [5/9] Vacuuming system journal logs...")
	vacuumJournalLogs(hasSudo, deps)

	fmt.Fprintln(deps.Stdout, "  [6/9] Removing disabled snap revisions...")
	cleanDisabledSnaps(hasSudo, deps)

	fmt.Fprintln(deps.Stdout, "  [7/9] Clearing thumbnail cache...")
	warnCleanupErr(RemoveDirContents(filepath.Join(home, ".cache", "thumbnails")), deps)
	deps.NotifyOK(deps.Stdout, "Thumbnail cache cleared")

	fmt.Fprintln(deps.Stdout, "  [8/9] Cleaning developer caches...")
	warnCleanupErr(RemoveCachePath(filepath.Join(home, ".cache", "pre-commit")), deps)
	warnCleanupErr(RemoveCachePath(filepath.Join(home, ".cache", "go-build")), deps)
	deps.NotifyOK(deps.Stdout, "Developer caches cleared")

	fmt.Fprintln(deps.Stdout, "  [9/9] Syncing disk buffers...")
	syscall.Sync()
	deps.NotifyOK(deps.Stdout, "Disk synced")
	fmt.Fprintln(deps.Stdout, "")

	runHeavyLinuxCleanup(hasSudo, deps)
	cleanLinuxChromeCache(home, deps)
	printTopMemoryProcesses(deps)

	after := captureLinuxSnapshot(home, isSameFS)
	freedKB := int64(after.rootAvailKB) - int64(before.rootAvailKB)
	totalKB := int64(before.rootTotalKB)
	if !isSameFS {
		freedKB += int64(after.homeAvailKB) - int64(before.homeAvailKB)
		totalKB += int64(before.homeTotalKB)
	}
	ramFreedMB := after.memAvailMB - before.memAvailMB

	printLinuxSnapshot("After Cleanup:", after, isSameFS, deps)
	printSummaryBox(freedKB, totalKB, ramFreedMB, deps)
	deps.NotifyOK(deps.Stdout, "System cleanup completed.")
	deps.NextSteps(deps.Stdout, []string{"reta doctor      Verify system health"})
	return nil
}
