package cli

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInfoAddContextCopiesAndLinks(t *testing.T) {
	sourceDir := t.TempDir()
	cswitchDir := t.TempDir()
	original := filepath.Join(sourceDir, "app.conf")
	if err := os.WriteFile(original, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := TakeArgs()
	cmd.DirPath = cswitchDir
	info, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}
	if err := info.AddTrackedFile(original); err != nil {
		t.Fatal(err)
	}
	context, err := info.AddContext("new")
	if err != nil {
		t.Fatal(err)
	}
	if context.Name != "new" || context.Path != filepath.Join(cswitchDir, "new") {
		t.Fatalf("unexpected context metadata: %+v", context)
	}
	if info.ActiveContext != "new" {
		t.Fatalf("active context = %q, want new", info.ActiveContext)
	}

	var short string
	for candidate, absolute := range info.Paths {
		if absolute == original {
			short = candidate
			break
		}
	}
	if short == "" {
		t.Fatalf("no reversible path stored for %q: %+v", original, info.Paths)
	}
	copied := filepath.Join(context.Path, short)
	data, err := os.ReadFile(copied)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("copied content = %q, want hello", data)
	}
	fileInfo, err := os.Lstat(original)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("original file was not replaced with a symlink")
	}
	target, err := os.Readlink(original)
	if err != nil {
		t.Fatal(err)
	}
	if target != copied {
		t.Fatalf("symlink target = %q, want %q", target, copied)
	}

	second, err := info.AddContext("other")
	if err != nil {
		t.Fatal(err)
	}
	secondCopy := filepath.Join(second.Path, short)
	data, err = os.ReadFile(secondCopy)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("second context content = %q, want hello", data)
	}
	target, err = os.Readlink(original)
	if err != nil {
		t.Fatal(err)
	}
	if target != secondCopy {
		t.Fatalf("symlink target = %q, want %q", target, secondCopy)
	}

	reloaded, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(reloaded.Paths, info.Paths) {
		t.Fatalf("reloaded paths = %v, want %v", reloaded.Paths, info.Paths)
	}
}

func TestUntrackingFilesWithinContextDir(t *testing.T) {
	sourceDir := t.TempDir()
	dir := t.TempDir()
	cmd := TakeArgs()
	cmd.DirPath = dir
	info, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}

	nestedDir := filepath.Join(sourceDir, "nested")
	err = os.MkdirAll(nestedDir, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		err = os.WriteFile(filepath.Join(nestedDir, string(byte(i+'a'))), []byte("x"), 0o755)
		if err != nil {
			t.Fatal(err)
		}
	}

	filea := filepath.Join(nestedDir, "a")
	fileb := filepath.Join(nestedDir, "b")
	err = info.AddTrackedFiles([]string{filea, fileb})
	if err != nil {
		t.Fatal(err)
	}

	parts := strings.Split(sourceDir, string(filepath.Separator))
	ctxName := parts[len(parts)-1]
	got, err := info.AddContext(ctxName)
	if err != nil {
		t.Fatal(err)
	}
	expect := Context{
		Name: ctxName,
		Path: filepath.Join(dir, ctxName),
		Files: map[string]string{
			"a": filea,
			"b": fileb,
		},
	}
	if !got.Eql(expect) {
		t.Fatalf("Expected context: %+v\nfound context: %+v", expect, got)
	}

	// the directory should stay after this
	err = info.RemoveTrackedFile(filea)
	if err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(got.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatalf("%q is not supposed to be empty", got.Path)
	}

	// now the directory should be removed
	err = info.RemoveTrackedFile(fileb)
	if err != nil {
		t.Fatal(err)
	}

	entries, err = os.ReadDir(got.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("%q is expected to be empty but found %v", got.Path, entries)
	}
}

func TestInfoGetContext(t *testing.T) {
	dir := t.TempDir()
	cmd := TakeArgs()
	cmd.DirPath = dir
	info, err := cmd.GetInfo()
	if err != nil {
		t.Fatal(err)
	}
	context, err := info.AddContext("dark")
	if err != nil {
		t.Fatal(err)
	}
	got, err := info.GetContext("dark")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Eql(context) {
		t.Fatalf("GetContext() = %+v, want %+v", got, context)
	}
}
