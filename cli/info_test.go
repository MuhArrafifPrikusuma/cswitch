package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInfoGetRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cmd := TakeArgs()
	cmd.DirPath = dir

	info, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}
	info.Randomize = true
	if err := info.UpdateInfo(); err != nil {
		t.Fatal(err)
	}

	got, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Randomize {
		t.Fatal("info change was not saved")
	}
	// this is done to check whether file exist or not
	if _, err := os.Stat(filepath.Join(dir, "info.toml")); err != nil {
		t.Fatal(err)
	}
}

// NOTE: this doesn't test directory traversal
func FuzzInfoFileTracking(f *testing.F) {
	// 1. Seed with normal filenames, nested paths, and tricky edge cases
	seeds := []string{
		"note.txt",
		"nested/dir/note.txt",
		".hidden-file",
		"file with spaces.md",
		"../outside.txt",
		"",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	// 2. Single f.Fuzz call taking a fuzzable parameter (relPath)
	f.Fuzz(func(t *testing.T, relPath string) {
		dir := t.TempDir()
		sourceDir := t.TempDir()

		cmd := TakeArgs()
		cmd.DirPath = dir
		info, err := cmd.GetInfo()
		if err != nil {
			t.Fatal(err)
		}

		// Case A: Tracking a file inside the cswitch-maintained directory must fail
		inside := filepath.Join(dir, relPath)
		// Ensure it actually resolves inside dir and isn't dir itself
		if rel, err := filepath.Rel(dir, inside); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := info.AddTrackedFile(inside); err == nil {
				t.Fatal(err)
			}

		}

		// Case B: Create a valid file inside sourceDir to test Add -> Verify -> Remove lifecycle
		outside := filepath.Join(sourceDir, relPath)
		rel, err := filepath.Rel(sourceDir, outside)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			// Skip fuzz inputs that escape sourceDir or resolve to sourceDir itself
			return
		}

		if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
			// Skip OS-invalid paths (e.g., NUL bytes, names > 255 chars, file/dir collisions)
			return
		}
		if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
			return
		}

		// 1. Add tracked file
		if err := info.AddTrackedFile(outside); err != nil {
			t.Fatalf("expected tracking %q to succeed, got error: %v", outside, err)
		}

		// 2. Verify state in Tracking slice and Paths map
		baseName := filepath.Base(outside)
		if !slices.Contains(info.Tracking, outside) {
			t.Fatalf("expected info.Tracking to contain %q, got: %v", outside, info.Tracking)
		}
		abs, ok := info.Paths[baseName]
		if !ok {
			t.Fatalf("expected info.Paths to hold %q as a key", baseName)
		}
		if abs != outside {
			t.Fatalf("expected path %q for %q, found %q", outside, baseName, abs)
		}

		// 3. Remove tracked file and verify cleanup
		if err := info.RemoveTrackedFile(outside); err != nil {
			t.Fatal(err)
		}
		if _, ok := info.Paths[baseName]; ok {
			t.Fatalf("expected %q to be removed from info.Paths", baseName)
		}
		if slices.Contains(info.Tracking, outside) {
			t.Fatalf("expected info.Tracking not to contain %q after removal", outside)
		}
	})
}
