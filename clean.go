package system

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	bytesPerKB = 1024
	bytesPerMB = 1024 * 1024
	bytesPerGB = 1024 * 1024 * 1024
	// PercentMultiplier converts ratios to percentages.
	PercentMultiplier = 100
)

func printCleanHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: reta clean")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Safe system cleanup (pip, python caches, trash, OS/developer caches)")
	fmt.Fprintln(w, "with optional heavy/browser cleanup and before/after disk/RAM summary.")
}

func warnCleanupErr(err error, deps Deps) {
	if err != nil {
		deps.NotifyWarn(deps.Stdout, err.Error())
	}
}

// RemoveCachePath deletes path recursively.
func RemoveCachePath(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("removing %s: %w", path, err)
	}
	return nil
}

// CleanPythonCaches searches home and removes __pycache__ and *.pyc files safely.
func CleanPythonCaches(home string) error {
	if strings.TrimSpace(home) == "" {
		return fmt.Errorf("home directory path is empty")
	}
	skipDirs := map[string]bool{
		".git": true, "node_modules": true, "venv": true, ".venv": true,
		".pyenv": true, ".conda": true, ".virtualenvs": true, ".cache": true,
	}
	var errs []error
	walkErr := filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, fmt.Errorf("accessing %s: %w", p, err))
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != home && skipDirs[name] {
				return filepath.SkipDir
			}
			if name == "__pycache__" {
				if rmErr := os.RemoveAll(p); rmErr != nil {
					errs = append(errs, fmt.Errorf("removing %s: %w", p, rmErr))
				}
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, ".pyc") {
			if rmErr := os.Remove(p); rmErr != nil {
				errs = append(errs, fmt.Errorf("removing %s: %w", p, rmErr))
			}
		}
		return nil
	})
	if walkErr != nil {
		errs = append(errs, fmt.Errorf("walking %s: %w", home, walkErr))
	}
	return errors.Join(errs...)
}

// PurgePipCache runs pip cache purge and deletes extra directory paths.
func PurgePipCache(extraDirs ...string) error {
	var errs []error
	if _, err := exec.LookPath("pip"); err == nil {
		if runErr := exec.Command("pip", "cache", "purge").Run(); runErr != nil {
			errs = append(errs, fmt.Errorf("running pip cache purge: %w", runErr))
		}
	} else if _, err := exec.LookPath("pip3"); err == nil {
		if runErr := exec.Command("pip3", "cache", "purge").Run(); runErr != nil {
			errs = append(errs, fmt.Errorf("running pip3 cache purge: %w", runErr))
		}
	}
	for _, dir := range extraDirs {
		if dir == "" {
			continue
		}
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", dir, rmErr))
		}
	}
	return errors.Join(errs...)
}

// RemoveDirContents deletes all children inside dir without deleting the directory itself.
func RemoveDirContents(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("reading %s: %w", dir, err)
	}
	var errs []error
	for _, entry := range entries {
		target := filepath.Join(dir, entry.Name())
		if rmErr := os.RemoveAll(target); rmErr != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", target, rmErr))
		}
	}
	return errors.Join(errs...)
}

// RunCleanWithDeps executes system cleanup with injected dependencies.
func RunCleanWithDeps(args []string, deps Deps) error {
	d := deps.withDefaults()
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			printCleanHelp(d.Stdout)
			return nil
		}
		if strings.HasPrefix(arg, "-") {
			return exitErr(2, "unknown option: %s", arg)
		}
	}
	return runPlatformClean(d)
}

// RunClean executes system cleanup with default dependencies.
func RunClean(args []string) error {
	return RunCleanWithDeps(args, Deps{})
}
