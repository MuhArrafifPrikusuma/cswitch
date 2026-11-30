package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Context struct {
	Name  string
	Path  string
	Files map[string]string
}

func (info *Info) HasContext(name string) bool {
	return info.isContextExist(name)
}

func (info *Info) AddContext(name string) (Context, error) {
	if err := validateContextName(name); err != nil {
		return Context{}, err
	}
	if info.isContextExist(name) {
		return Context{}, fmt.Errorf("context %q already exists", name)
	}
	if len(info.Tracking) > 0 && len(info.Paths) == 0 {
		if err := info.mapPaths(); err != nil {
			return Context{}, err
		}
	}

	context := Context{
		Name:  name,
		Path:  info.getContextPath(name),
		Files: info.Paths,
	}
	if err := os.MkdirAll(context.Path, 0o755); err != nil {
		return Context{}, err
	}
	if err := context.generateFiles(); err != nil {
		os.RemoveAll(context.Path)
		return Context{}, err
	}

	info.Contexts = append(info.Contexts, name)
	previousActive := info.ActiveContext
	if err := info.UseContext(name); err != nil {
		info.Contexts = info.Contexts[:len(info.Contexts)-1]
		info.ActiveContext = previousActive
		os.RemoveAll(context.Path)
		return Context{}, err
	}
	return context, nil
}

func (info *Info) GetContext(name string) (Context, error) {
	if err := info.contextMustExist(name); err != nil {
		return Context{}, err
	}
	return Context{
		Name:  name,
		Path:  info.getContextPath(name),
		Files: info.Paths,
	}, nil
}

func (info *Info) UseContext(name string) error {
	if err := info.contextMustExist(name); err != nil {
		return err
	}
	if err := info.pointTrackedFilesTo(name); err != nil {
		return err
	}
	info.ActiveContext = name
	return info.UpdateInfo()
}

func (info *Info) pointTrackedFilesTo(name string) error {
	contextPath := info.getContextPath(name)
	targets := make(map[string]string, len(info.Paths))
	for short, original := range info.Paths {
		if !safeRelativePath(short) {
			return fmt.Errorf("invalid generated path %q", short)
		}
		target := filepath.Join(contextPath, short)
		if !pathWithin(contextPath, target) {
			return fmt.Errorf("generated path %q escapes context directory", short)
		}
		info, err := os.Lstat(target)
		if err != nil {
			return fmt.Errorf("context file %q: %w", target, err)
		}
		if info.IsDir() {
			return fmt.Errorf("context file %q is a directory", target)
		}
		targets[original] = target
	}
	for original, target := range targets {
		if err := replaceWithSymlink(original, target); err != nil {
			return fmt.Errorf("link %q to %q: %w", original, target, err)
		}
	}
	return nil
}

type backup struct {
	actualDir string
	backupDir string
}

func makeBackup(ctx *Context) (backup, error) {
	tempDir, err := os.MkdirTemp("", ".backup-*")
	if err != nil {
		return backup{}, err
	}
	return backup{
		actualDir: ctx.Path,
		backupDir: tempDir,
	}, os.CopyFS(tempDir, os.DirFS(ctx.Path))
}

func (bk *backup) restore() error {
	return os.CopyFS(bk.actualDir, os.DirFS(bk.backupDir))
}

// NOTE: make this recoverable on failure
func (info *Info) RemoveContexts(names []string) error {
	if len(names) == 0 {
		return errors.New("Are you trying to remove nothing?")
	}
	origContexts := slices.Clone(info.Contexts)
	origActiveContext := info.ActiveContext
	workingContexts := slices.Clone(info.Contexts)

	backups := make([]backup, 0, len(names))
	var deferDelete struct {
		ctx  Context
		name string
	}

	rollback := func(cause error) error {
		for _, bk := range backups {
			if err := bk.restore(); err != nil {
				return err
			}
		}
		info.Contexts = origContexts
		info.ActiveContext = origActiveContext
		return cause
	}
	for _, name := range names {
		ctx, err := info.GetContext(name)
		if err != nil {
			return rollback(err)
		}
		if info.ActiveContext == name {
			deferDelete.name = name
			deferDelete.ctx = ctx
			continue
		}
		if info.DefaultContext == name {
			info.DefaultContext = ""
		}

		idx := slices.Index(workingContexts, name)
		if idx < 0 {
			return rollback(fmt.Errorf("couldn't find %q", name))
		}

		backup, err := makeBackup(&ctx)
		if err != nil {
			return rollback(err)
		}

		err = ctx.delete()
		if err != nil {
			return rollback(err)
		}

		backups = append(backups, backup)
		workingContexts = slices.Delete(workingContexts, idx, idx+1)
	}
	if deferDelete.name != "" {
		idx := slices.Index(workingContexts, deferDelete.name)
		if idx < 0 {
			return rollback(fmt.Errorf("%q not found!", deferDelete.name))
		}

		backup, err := makeBackup(&deferDelete.ctx)
		if err != nil {
			return rollback(err)
		}

		err = deferDelete.ctx.deleteAndUndoAllLinks(idx, workingContexts)
		if err != nil {
			return rollback(err)
		}

		backups = append(backups, backup)
		workingContexts = slices.Delete(workingContexts, idx, idx+1)

		info.ActiveContext = ""
	}
	info.Contexts = workingContexts

	err := info.UpdateInfo()
	if err != nil {
		return rollback(err)
	}
	return nil
}

func (ctx *Context) deleteAndUndoAllLinks(idx int, ctxsCopy []string) error {
	err := ctx.undoAllLinks()
	if err != nil {
		return err
	}

	err = ctx.delete()
	if err != nil {
		return err
	}
	ctxsCopy = slices.Delete(ctxsCopy, idx, idx+1)
	return nil
}

// remove all links from this context and copy it's configuration file into
// the new file
func (ctx *Context) undoAllLinks() error {
	for _, orig := range ctx.Files {
		if err := symlinkToRegularFile(orig); err != nil {
			return err
		}
	}
	return nil
}

func (info *Info) RemoveContext(name string) error {
	return info.RemoveContexts([]string{name})
}

func (ctx *Context) generateFiles() error {
	for short, original := range ctx.Files {
		if err := ctx.generateCSwitchMaintainedFile(short, original); err != nil {
			return err
		}
	}
	return nil
}

func (ctx *Context) removeFiles(toRemove []string) error {
	for _, torm := range toRemove {
		if err := ctx.removeCSwitchMaintainedFile(torm); err != nil {
			return err
		}
	}
	return nil
}

func (ctx *Context) generateCSwitchMaintainedFile(shortpath, origpath string) error {
	fullpath := ctx.fullContextPath(shortpath)
	yes, err := fileExist(fullpath)
	if err != nil {
		return err
	}
	if !yes {
		return ctx.generateFile(shortpath, origpath)
	}
	return nil
}

func (ctx *Context) removeCSwitchMaintainedFile(shortpath string) error {
	fullpath := ctx.fullContextPath(shortpath)
	yes, err := fileExist(fullpath)
	if err != nil {
		return err
	}
	if !yes {
		return fmt.Errorf("%q doesn't exist!", fullpath)
	}
	return ctx.removeFile(shortpath)
}

func fileExist(target string) (bool, error) {
	in, err := os.Stat(target)
	if err == nil {
		return !in.IsDir(), nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (ctx *Context) generateFile(shortpath, origpath string) error {
	if !safeRelativePath(shortpath) {
		return fmt.Errorf("invalid generated path %q", shortpath)
	}
	target := ctx.fullContextPath(shortpath)
	if !pathWithin(ctx.Path, target) {
		return fmt.Errorf("generated path %q escapes context directory", shortpath)
	}
	if err := copyFile(target, origpath); err != nil {
		return fmt.Errorf("copy %q to %q: %w", origpath, target, err)
	}
	return nil
}

func (ctx *Context) removeFile(shortpath string) error {
	if !safeRelativePath(shortpath) {
		return fmt.Errorf("invalid generated path %q", shortpath)
	}
	path := ctx.fullContextPath(shortpath)
	if !pathWithin(ctx.Path, path) {
		return fmt.Errorf("generated path %q escapes context directory", shortpath)
	}
	return os.Remove(path)
}

func (ctx *Context) removeEmptyDirs() error {
	dirs, err := findNestedDirs(ctx.Path)
	if err != nil {
		return err
	}
	return removeEmptyDirs(dirs)
}

// delete this context
func (ctx *Context) delete() error {
	return os.RemoveAll(ctx.Path)
}

func (ctx *Context) fullContextPath(short string) string {
	return filepath.Join(ctx.Path, short)
}

func (ctx *Context) syncAddedFiles() error {
	return ctx.generateFiles()
}

func (ctx *Context) syncRemovedFiles(toRemove []string) error {
	err := ctx.removeFiles(toRemove)
	if err != nil {
		return err
	}
	return ctx.removeEmptyDirs()
}

func (ctx Context) Eql(other Context) bool {
	if ctx.Name != other.Name || ctx.Path != other.Path || len(ctx.Files) != len(other.Files) {
		return false
	}
	for short, original := range ctx.Files {
		if other.Files[short] != original {
			return false
		}
	}
	return true
}

func validateContextName(name string) error {
	if name == "" {
		return errors.New("context name cannot be empty")
	}
	// name should not be a valid file or dir path
	if filepath.IsAbs(name) || filepath.Clean(name) != name || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid context name %q", name)
	}
	return nil
}
