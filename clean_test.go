package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanRunHelpAndUnknownOption(t *testing.T) {
	silenceStdio(t)
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertExitCode(t, RunClean(tc.args), tc.code)
		})
	}
}

func TestCleanPythonCachesRespectsSkipDirs(t *testing.T) {
	home := t.TempDir()

	files := []struct {
		rel      string
		wantKept bool
	}{
		{filepath.Join("proj", "__pycache__", "mod.cpython-312.pyc"), false},
		{filepath.Join("proj", "old.pyc"), false},
		{filepath.Join("proj", "app.py"), true},
		{filepath.Join("proj", ".venv", "__pycache__", "keep.pyc"), true},
		{filepath.Join("proj", "node_modules", "keep.pyc"), true},
	}
	for _, f := range files {
		writeTestFile(t, filepath.Join(home, f.rel), "x")
	}

	if err := CleanPythonCaches(home); err != nil {
		t.Fatalf("CleanPythonCaches failed: %v", err)
	}

	for _, f := range files {
		full := filepath.Join(home, f.rel)
		if f.wantKept {
			assertFileExists(t, full)
		} else {
			assertFileNotExists(t, full)
		}
	}
	assertFileNotExists(t, filepath.Join(home, "proj", "__pycache__"))
}

func TestRemoveDirContentsKeepsParentDir(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "sub", "item.txt"), "data")
	writeTestFile(t, filepath.Join(dir, "top.txt"), "data")

	if err := RemoveDirContents(dir); err != nil {
		t.Fatalf("RemoveDirContents failed: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("expected parent dir to remain: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty dir, got %d entries", len(entries))
	}
}

func TestPurgePipCacheRemovesExtraDirs(t *testing.T) {
	t.Setenv("PATH", "")

	dirA := filepath.Join(t.TempDir(), "pip-cache-a")
	dirB := filepath.Join(t.TempDir(), "pip-cache-b")
	for _, d := range []string{dirA, dirB} {
		writeTestFile(t, filepath.Join(d, "wheel.whl"), "x")
	}

	if err := PurgePipCache("", dirA, dirB); err != nil {
		t.Fatalf("PurgePipCache failed: %v", err)
	}

	for _, d := range []string{dirA, dirB} {
		assertFileNotExists(t, d)
	}
}

func TestCleanHelpersEdgeCases(t *testing.T) {
	for _, blank := range []string{"", "   "} {
		if err := CleanPythonCaches(blank); err == nil {
			t.Fatalf("CleanPythonCaches(%q) expected error, got nil", blank)
		}
	}

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if err := RemoveDirContents(missing); err != nil {
		t.Fatalf("RemoveDirContents(missing) = %v, want nil", err)
	}

	regularFile := writeTestFile(t, filepath.Join(t.TempDir(), "file.txt"), "data")
	if err := RemoveDirContents(regularFile); err == nil {
		t.Fatal("RemoveDirContents(file) expected error, got nil")
	}

	if err := RemoveCachePath(regularFile); err != nil {
		t.Fatalf("RemoveCachePath(file) failed: %v", err)
	}
	assertFileNotExists(t, regularFile)
	if err := RemoveCachePath(missing); err != nil {
		t.Fatalf("RemoveCachePath(missing) = %v, want nil", err)
	}
}
