package cli_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"cswitch/cli"
)

func TestInfoGetRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cmd := cli.TakeArgs()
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

func TestInfoFileTracking(t *testing.T) {
	sourceDir := t.TempDir()
	dir := t.TempDir()
	cmd := cli.TakeArgs()
	cmd.DirPath = dir
	info, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}

	// tracking file inside cswtich maintained directory
	// expected failure
	{
		inside := filepath.Join(dir, "note.txt")
		if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := info.AddTrackedFile(inside); err == nil {
			t.Fatal("expected tracking a cswitch-dir file to fail")
		}
	}

	filename := "note.txt"
	outside := filepath.Join(sourceDir, filename)
	{
		if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := info.AddTrackedFile(outside); err != nil {
			t.Fatalf("expected tracking %q to succeed but failed with error: %v", outside, err)
		}
	}

	// check whether outside is tracked within the tracking list
	{
		if !slices.Contains(info.Tracking, outside) {
			t.Fatalf("expected info.Tracking to contain %q but all it contains is: %v", outside, info.Tracking)
		}
		abs, ok := info.Paths[filename]
		if !ok {
			t.Fatalf("expected info.Paths to hold %q as a key", filename)
		}
		if abs != outside {
			t.Fatalf("absolute path of %q expected to be: %q but found: %q", filename, outside, abs)
		}
	}

	// try removing it
	{
		err := info.RemoveTrackedFile(outside)
		if err != nil {
			t.Fatal(err)
		}
		_, ok := info.Paths[filename]
		if ok {
			t.Fatalf("%q is expected to not exist", filename)
		}
		if slices.Contains(info.Tracking, outside) {
			t.Fatalf("info.Tracking still contain %q", outside)
		}
	}
}
