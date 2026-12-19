//go:build darwin

package system

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func cleanDarwinChromeCache(home string, deps Deps) {
	palette := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s── Google Chrome Cache ──%s\n", palette.Yellow, palette.Reset)
	deps.NotifyDim(deps.Stdout, "Note: Running Chrome instances will be terminated.")
	if !deps.ConfirmYes(deps.Stdout, "  Clean Google Chrome cache? [y/N] ") {
		fmt.Fprintln(deps.Stdout, "")
		deps.NotifyDim(deps.Stdout, "Chrome cache cleanup skipped.")
		return
	}
	fmt.Fprintln(deps.Stdout, "")
	if exec.Command("pgrep", "-x", "Google Chrome").Run() == nil {
		if err := exec.Command("pkill", "-x", "Google Chrome").Run(); err != nil {
			deps.NotifyWarn(deps.Stdout, fmt.Sprintf("terminating Chrome: %v", err))
		}
		time.Sleep(unixChromeCloseDelay)
	}
	warnCleanupErr(RemoveDirContents(filepath.Join(home, "Library", "Caches", "Google", "Chrome")), deps)
	chromeApp := filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	profiles, globErr := filepath.Glob(filepath.Join(chromeApp, "Profile *"))
	if globErr != nil {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("listing Chrome profiles: %v", globErr))
	}
	profiles = append([]string{filepath.Join(chromeApp, "Default")}, profiles...)
	for _, prof := range profiles {
		if info, err := os.Stat(prof); err == nil && info.IsDir() {
			warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Code Cache")), deps)
			warnCleanupErr(RemoveDirContents(filepath.Join(prof, "GPUCache")), deps)
			warnCleanupErr(RemoveDirContents(filepath.Join(prof, "Service Worker", "CacheStorage")), deps)
		}
	}
	deps.NotifyOK(deps.Stdout, "Chrome cache cleared")
}

func runPlatformClean(deps Deps) error {
	palette := deps.Colors()
	home, err := deps.HomeDir()
	if err != nil {
		return wrapErr(1, err, "resolving home directory")
	}
	if home == "" {
		return exitErr(1, "home directory path is empty")
	}
	fmt.Fprintln(deps.Stdout, "reta clean")
	fmt.Fprintln(deps.Stdout, "")

	rUsedBefore, rAvailBefore, beforeAvailKB, totalKB, rPctBefore := UnixDiskStats(home)

	fmt.Fprintf(deps.Stdout, "  %sBefore Cleanup:%s\n", palette.Bold, palette.Reset)
	fmt.Fprintf(deps.Stdout, "    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", rUsedBefore, rAvailBefore, rPctBefore)
	fmt.Fprintln(deps.Stdout, "")

	fmt.Fprintf(deps.Stdout, "  %s── Safe Cleanup ──%s\n", palette.Yellow, palette.Reset)

	fmt.Fprintln(deps.Stdout, "  [1/5] Purging pip cache...")
	warnCleanupErr(PurgePipCache(
		filepath.Join(home, ".cache", "pip"),
		filepath.Join(home, "Library", "Caches", "pip"),
	), deps)
	deps.NotifyOK(deps.Stdout, "pip cache cleared")

	fmt.Fprintln(deps.Stdout, "  [2/5] Cleaning Homebrew cache...")
	if _, err := exec.LookPath("brew"); err == nil {
		if err := exec.Command("brew", "cleanup", "-s").Run(); err != nil {
			deps.NotifyWarn(deps.Stdout, fmt.Sprintf("brew cleanup failed: %v", err))
		} else {
			deps.NotifyOK(deps.Stdout, "Homebrew cache cleaned")
		}
	} else {
		deps.NotifyDim(deps.Stdout, "Homebrew cleanup skipped.")
	}

	fmt.Fprintln(deps.Stdout, "  [3/5] Removing Python cache files...")
	warnCleanupErr(CleanPythonCaches(home), deps)
	deps.NotifyOK(deps.Stdout, "Python caches removed")

	fmt.Fprintln(deps.Stdout, "  [4/5] User trash bin...")
	trashDir := filepath.Join(home, ".Trash")
	if entries, err := os.ReadDir(trashDir); err == nil && len(entries) > 0 {
		if deps.ConfirmYes(deps.Stdout, "    Empty user trash bin permanently? [y/N] ") {
			warnCleanupErr(RemoveDirContents(trashDir), deps)
			deps.NotifyOK(deps.Stdout, "Trash emptied")
		} else {
			deps.NotifyDim(deps.Stdout, "Trash cleanup skipped.")
		}
	} else {
		deps.NotifyDim(deps.Stdout, "Trash is already empty.")
	}

	fmt.Fprintln(deps.Stdout, "  [5/5] Cleaning developer caches...")
	warnCleanupErr(RemoveCachePath(filepath.Join(home, ".cache", "pre-commit")), deps)
	warnCleanupErr(RemoveCachePath(filepath.Join(home, ".cache", "go-build")), deps)
	warnCleanupErr(RemoveCachePath(filepath.Join(home, "Library", "Caches", "go-build")), deps)
	deps.NotifyOK(deps.Stdout, "Developer caches cleared")
	fmt.Fprintln(deps.Stdout, "")

	cleanDarwinChromeCache(home, deps)
	fmt.Fprintln(deps.Stdout, "")

	fmt.Fprintf(deps.Stdout, "  %s── Top 10 Memory Consuming Processes ──%s\n", palette.Yellow, palette.Reset)
	if out, psErr := exec.Command("ps", "aux", "-m").Output(); psErr == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for i := 0; i < len(lines) && i < topProcessLinesLimit; i++ {
			fmt.Fprintf(deps.Stdout, "    %s\n", lines[i])
		}
	}
	fmt.Fprintln(deps.Stdout, "")

	rUsedAfter, rAvailAfter, afterAvailKB, _, rPctAfter := UnixDiskStats(home)
	freedKB := int64(afterAvailKB) - int64(beforeAvailKB)
	fmt.Fprintf(deps.Stdout, "  %sAfter Cleanup:%s\n", palette.Bold, palette.Reset)
	fmt.Fprintf(deps.Stdout, "    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", rUsedAfter, rAvailAfter, rPctAfter)
	fmt.Fprintln(deps.Stdout, "")
	if freedKB > 0 && totalKB > 0 {
		pct := (float64(freedKB) / float64(totalKB)) * PercentMultiplier
		fmt.Fprintf(deps.Stdout, "    • Disk Space Freed : %s%.1f MB%s (%.2f%%)\n\n", palette.Green, float64(freedKB)/bytesPerKB, palette.Reset, pct)
	} else {
		fmt.Fprint(deps.Stdout, "    • Disk Space Freed : 0 B (No net change)\n\n")
	}

	deps.NotifyOK(deps.Stdout, "System cleanup completed.")
	deps.NextSteps(deps.Stdout, []string{"reta doctor      Verify system health"})
	return nil
}
