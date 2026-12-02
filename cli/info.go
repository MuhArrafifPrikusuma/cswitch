package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/pelletier/go-toml"
	"golang.org/x/sync/errgroup"
)

const infoFileName = "info.toml"

var cswitch_dir string

type Info struct {
	// this does exactly nothing
	Randomize     bool
	ActiveContext string
	// tracking is only here in order to provide easy access to the tracked files
	// absolute paths
	Tracking       []string
	Contexts       []string
	DefaultContext string
	Paths          map[string]string
}

func (*Info) SetInfoDir(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	cswitch_dir = abs
	return nil
}

func (info *Info) getInfo() (bool, error) {
	path, err := info.infoPath()
	if err != nil {
		return false, err
	}
	file, err := os.Open(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	default:
	}
	defer file.Close()

	content, err := io.ReadAll(file)
	if err != nil {
		return false, err
	}
	if len(content) == 0 {
		return true, nil
	}
	if err := toml.Unmarshal(content, info); err != nil {
		return false, fmt.Errorf("parse info %q: %w", path, err)
	}
	if info.Paths == nil {
		info.Paths = make(map[string]string)
	}
	return true, nil
}

func (info *Info) newInfo() error {
	if info.Paths == nil {
		info.Paths = make(map[string]string)
	}
	return info.UpdateInfo()
}

func (info *Info) UpdateInfo() error {
	path, err := info.infoPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content, err := toml.Marshal(info)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return os.WriteFile(path, content, 0o644)
}

// NOTE: this should also automatically link all new files
func (info *Info) syncAllAddedFiles() error {
	var g errgroup.Group
	for _, name := range info.Contexts {
		g.Go(func() error {
			return info.syncAddedFiles(name)
		})
	}
	return g.Wait()
}

func (info *Info) syncAllRemovedFiles(toRemove []string) error {
	var g errgroup.Group
	contexts := make(chan string, len(info.Contexts))

	workers := runtime.NumCPU()
	if workers < 0 {
		workers = 1
	}

	for range workers {
		g.Go(func() error {
			for ctx := range contexts {
				err := info.syncRemovedFiles(ctx, toRemove)
				if err != nil {
					return err
				}
			}
			return nil
		})
	}
	for _, ctxName := range info.Contexts {
		contexts <- ctxName
	}
	close(contexts)
	return g.Wait()
}

func (info *Info) syncAddedFiles(contextName string) error {
	t, err := info.GetContext(contextName)
	if err != nil {
		return err
	}
	return t.syncAddedFiles()
}

func (info *Info) syncRemovedFiles(contextName string, toRemove []string) error {
	t, err := info.GetContext(contextName)
	if err != nil {
		return err
	}
	return t.syncRemovedFiles(toRemove)
}

func (info *Info) infoPath() (string, error) {
	if cswitch_dir == "" {
		return "", errors.New("cswitch directory not set")
	}
	return filepath.Join(cswitch_dir, infoFileName), nil
}

func (info *Info) getContextPath(name string) string {
	return filepath.Join(cswitch_dir, name)
}

func (info *Info) mapPaths() error {
	paths, err := shortestUniquePaths(info.Tracking)
	if err != nil {
		return err
	}
	info.Paths = paths
	return nil
}

func (info *Info) contextMustExist(name string) error {
	if !info.isContextExist(name) {
		return fmt.Errorf("context %q does not exist", name)
	}
	return nil
}

func (info *Info) isContextExist(name string) bool {
	return slices.Contains(info.Contexts, name)
}

func (info *Info) UseDefaultContext() error {
	if info.DefaultContext == "" {
		return errors.New("default context not set")
	}
	return info.UseContext(info.DefaultContext)
}

func (info *Info) SetDefaultContext(name string) error {
	if err := info.contextMustExist(name); err != nil {
		return err
	}
	info.DefaultContext = name
	return info.UpdateInfo()
}

func (info *Info) getTrackedFiles(paths []string) []string {
	tracked, _ := info.splitTrackedAndUntracked(paths)
	return tracked
}

func (info *Info) getUntrackedFiles(paths []string) []string {
	_, untracked := info.splitTrackedAndUntracked(paths)
	return untracked
}

func (info *Info) splitTrackedAndUntracked(paths []string) (tracked, untracked []string) {
	tracked = make([]string, 0, len(paths))
	untracked = make([]string, 0, len(paths))
	for _, path := range paths {
		if info.isTracked(path) {
			tracked = append(tracked, path)
		} else {
			untracked = append(untracked, path)
		}
	}
	return tracked, untracked
}

func (info *Info) isTracked(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		panic(fmt.Sprintf("failed to resolve %q: %v", path, err))
	}
	return slices.Contains(info.Tracking, abs)
}
