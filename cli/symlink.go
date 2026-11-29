package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// copy from content from source file and to a new file
func copyFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return nil
}

// safely linking it to target file,
// please note that target should already exist before doing this operation
func replaceWithSymlink(original, target string) error {
	// NOTE: also make backup later
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(filepath.Dir(original), ".cswitch-link-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	tmpLink := filepath.Join(tmpDir, "link")
	if err := os.Symlink(absTarget, tmpLink); err != nil {
		return err
	}
	return os.Rename(tmpLink, original)
}

var ErrNotASymlink = errors.New("not a symlink")

func symlinkToRegularFile(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("%q is %w", abs, ErrNotASymlink)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	targetInfo, err := os.Stat(target)
	if err != nil {
		return err
	}
	if targetInfo.IsDir() {
		return fmt.Errorf("%q is a directory, not a regular file", target)
	}
	src, err := os.Open(target)
	if err != nil {
		return err
	}
	defer src.Close()

	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err = io.Copy(tmpFile, src); err != nil {
		return err
	}
	if err = tmpFile.Chmod(targetInfo.Mode()); err != nil {
		return err
	}
	if err = tmpFile.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
