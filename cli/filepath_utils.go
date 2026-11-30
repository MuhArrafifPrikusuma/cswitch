package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sync/errgroup"
)

// root marker acts as an assertion that every path that reaches this point
// will fail the program
const rootMarker = "__cswitch_root__"

func shortestUniquePaths(paths []string) (map[string]string, error) {
	// contain cleaned absolute path as that will be used
	// as a value to bring back short path to absolute path
	cleaned := make([]string, 0, len(paths))
	// parts of a absolute path
	partsByPath := make(map[string][]string, len(paths))
	// to map whether an absolute path appear twice
	// if so, this function returns an error
	seen := make(map[string]bool, len(paths))

	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if seen[abs] {
			return nil, fmt.Errorf("duplicate tracked path \x1b[2m%q\x1b[0m", abs)
		}
		seen[abs] = true
		parts, err := pathParts(abs)
		if err != nil {
			return nil, err
		}
		partsByPath[abs] = parts
		cleaned = append(cleaned, abs)
	}

	candidatesByPath := make(map[string][]string, len(cleaned))
	counts := make(map[string]int)
	for _, abs := range cleaned {
		parts := partsByPath[abs]
		candidates := make([]string, 0, len(parts)+1)
		for i := len(parts) - 1; i >= 0; i-- {
			candidates = append(candidates, filepath.Join(parts[i:]...))
		}
		candidates = append(candidates, filepath.Join(append([]string{rootMarker}, parts...)...))
		candidatesByPath[abs] = candidates
		for _, candidate := range candidates {
			counts[candidate]++
		}
	}

	result := make(map[string]string, len(cleaned))
	for _, abs := range cleaned {
		// check if candidates appear exactly once, if it appear more than once then
		// advance to the next candidate and so on, this ensure that all key
		// values of the result will be guranteed to be unique, as advancing
		// the candidate will reveal longer and longer path. if the last
		// candidate still appear more than once then it is impossibel to be unique
		// and this function return error
		for _, candidate := range candidatesByPath[abs] {
			if counts[candidate] != 1 {
				continue
			}
			result[candidate] = abs
			break
		}
		if !containsValue(result, abs) {
			return nil, fmt.Errorf("unable to create a unique path for %q", abs)
		}
	}
	return result, nil
}

// split path into parts and remove trailing slashes
func pathParts(path string) ([]string, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("path %q is not absolute", path)
	}
	// trim any trailing slashes
	trimmed := strings.TrimPrefix(filepath.ToSlash(path), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("root path %q cannot be tracked", path)
	}
	parts := strings.Split(trimmed, "/")
	for _, part := range parts {
		if isEmptyPath(part) {
			return nil, fmt.Errorf("invalid path %q", path)
		}
		if part == rootMarker {
			return nil, fmt.Errorf("path %q uses reserved component %q", path, rootMarker)
		}
	}
	return parts, nil
}

// ensure path is already cleaned and have no redundant parts
func safeRelativePath(path string) bool {
	if path == "" || filepath.IsAbs(path) {
		return false
	}
	cleaned := filepath.Clean(path)
	if cleaned != path || isEmptyPath(cleaned) {
		return false
	}
	for _, part := range strings.Split(cleaned, string(filepath.Separator)) {
		if isEmptyPath(part) {
			return false
		}
	}
	return true
}

func isEmptyPath(path string) bool {
	return path == "" || path == "." || path == ".."
}

// automatically unwrap if there is directory within paths
func unwrapPaths(paths []string) (allPaths []string, err error) {
	var g errgroup.Group

	ch := make(chan string, 128)
	buffer := make([]string, 0, 128)
	for _, path := range paths {
		path, err = filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		g.Go(func() error {
			return unwrapPath(path, ch)
		})
	}
	go func() {
		err = g.Wait()
		close(ch)
	}()
	for path := range ch {
		buffer = append(buffer, path)
	}
	if err != nil {
		return nil, err
	}
	return buffer, nil
}

func unwrapPath(path string, ch chan string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return unwrapDir(path, ch)
	}
	ch <- path
	return nil
}

func unwrapDir(basepath string, ch chan string) error {
	return filepath.WalkDir(basepath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ch <- path
		return nil
	})
}

// ensure path is safely contained within the root directory preventing
// traversal outside root
func pathWithin(root, path string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func removeEmptyDirs(paths []string) error {
	toRemove, err := findEmptyDirs(paths)
	if err != nil {
		return err
	}
	return removeDirs(toRemove)
}

func removeDirs(paths []string) error {
	for _, path := range paths {
		if !pathWithin(cswitch_dir, path) {
			return errors.New("Cannot remove paths outside cswitch directory")
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}

func findEmptyDirs(paths []string) ([]string, error) {
	buffer := make([]string, 0, len(paths))
	for _, path := range paths {
		yes, err := isDirEmpty(path)
		switch {
		case errors.Is(err, ErrNotADirectory):
		case err != nil:
			return nil, err
		}
		if yes {
			buffer = append(buffer, path)
		}
	}
	return buffer, nil
}

var ErrNotADirectory = fmt.Errorf("not a directory")

func isDirEmpty(dirPath string) (bool, error) {
	if !safeRelativePath(dirPath) {
		return false, fmt.Errorf("invalid path %q", dirPath)
	}
	info, err := os.Stat(dirPath)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%q is %w", dirPath, ErrNotADirectory)
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

// find nested dir within dirPath, this function will only scratch the surface directory
// and will not traverse nested directory
func findNestedDirs(dirPath string) ([]string, error) {
	dirs := make([]string, 0, 128)
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(dirPath, entry.Name()))
		}
	}
	return dirs, nil
}

func ignoreHidden(paths []string) []string {
	newPaths := make([]string, 0, len(paths))
	for _, path := range paths {
		_, file := filepath.Split(path)
		if strings.HasPrefix(file, ".") {
			continue
		}
		newPaths = append(newPaths, path)
	}
	return newPaths
}

func containsValue(m map[string]string, value string) bool {
	for _, current := range m {
		if current == value {
			return true
		}
	}
	return false
}
