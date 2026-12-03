package cli

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexflint/go-arg"
)

func findInfoDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("Could not find user home directory: %v\n", err)
	}
	return filepath.Join(homeDir, ".config", "cswitch")
}

var cswitch_dir_path = findInfoDir()

type track struct {
	Files         []string `arg:"positional" help:"files to track"`
	All           bool     `arg:"-a, --all" help:"include all files"`
	IgnoreTracked bool     `arg:"-i, --ignore" help:"ignore files that are already tracked"`
}

type untrack struct {
	Files           []string `arg:"positional" help:"files to untrack"`
	Recursive       bool     `arg:"-r, --recursive" help:"delist all tracked files"`
	IgnoreUntracked bool     `arg:"-i, --ignore" help:"ignore files that aren't tracked"`
}

type remove struct {
	ToRemove  []string `arg:"positional" help:"remove context"`
	Recursive bool     `arg:"-r, --recursive" help:"remove every context"`
}

type create struct {
	ContextName string `arg:"positional" help:"new context name"`
}

type use struct {
	To string `arg:"positional" help:"change context to"`
}

type contextList struct{}

type trackedList struct {
	ShowLinks bool `arg:"-l, --show-links" help:"show links"`
}

type setDefault struct {
	ContextName string `arg:"positional" help:"set ContextName as default context"`
}

type currentActive struct{}

type useDefault struct{}

type showDefault struct{}

type Command struct {
	DirPath       string         `arg:"--set-dir" help:"set custom info directory"`
	Track         *track         `arg:"subcommand:track" help:"track files to symlink"`
	UnTrack       *untrack       `arg:"subcommand:untrack" help:"untrack files and safely remove symlink"`
	Create        *create        `arg:"subcommand:create" help:"create a new context"`
	Use           *use           `arg:"subcommand:use" help:"switch active context"`
	Remove        *remove        `arg:"subcommand:remove" help:"remove context"`
	Rm            *remove        `arg:"subcommand:rm" help:"alias for remove"`
	TrackedList   *trackedList   `arg:"subcommand:tracked-ls" help:"list all tracked files"`
	ContextList   *contextList   `arg:"subcommand:context-ls" help:"list all context"`
	SetDefault    *setDefault    `arg:"subcommand:set-default"`
	CurrentActive *currentActive `arg:"subcommand:ca" help:"show currently active context"`
	UseDefault    *useDefault    `arg:"subcommand:default" help:"use default context"`
	ShowDefault   *showDefault   `arg:"subcommand:sd" help:"show default context"`
}

func TakeArgs() (cmd Command) {
	parser, err := arg.NewParser(arg.Config{}, &cmd)
	if err != nil {
		log.Fatalln(err.Error())
	}
	parser.MustParse(cliArgs())
	if cmd.DirPath == "" {
		cmd.DirPath = cswitch_dir_path
	}
	return cmd
}

// use this to make sure that it is testable
func cliArgs() []string {
	if !testing.Testing() {
		return os.Args[1:]
	}
	var filtered []string
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-test.") {
			continue
		}
		filtered = append(filtered, arg)
	}
	return filtered
}

func (cmd *Command) GetInfo() (Info, error) {
	var info Info
	err := info.SetInfoDir(cmd.DirPath)
	if err != nil {
		return Info{}, err
	}

	ok, err := info.getInfo()
	if err != nil {
		return Info{}, err
	}

	if !ok {
		if err := info.newInfo(); err != nil {
			return Info{}, err
		}
		return info, nil
	}

	if info.Paths == nil {
		if err := info.mapPaths(); err != nil {
			return Info{}, err
		}
		if err := info.UpdateInfo(); err != nil {
			return Info{}, err
		}
	}

	return info, nil
}

func (info *Info) AddTrackedFiles(files []string) error {
	added := make([]string, 0, len(files))
	for _, path := range files {
		abs, err := normalizePathToTrack(path)
		if err != nil {
			return err
		}
		if slices.Contains(info.Tracking, abs) || slices.Contains(added, abs) {
			return fmt.Errorf("%q is already tracked", path)
		}
		added = append(added, abs)
	}

	info.Tracking = append(info.Tracking, added...)
	if err := info.mapPaths(); err != nil {
		info.Tracking = info.Tracking[:len(info.Tracking)-len(added)]
		return err
	}

	err := info.syncAllAddedFiles()
	if err != nil {
		return err
	}

	if info.ActiveContext != "" {
		return info.UseContext(info.ActiveContext)
	}

	return info.UpdateInfo()
}

func (info *Info) AddTrackedFile(path string) error {
	return info.AddTrackedFiles([]string{path})
}

// RemoveTrackedFiles removes each path in paths from Tracking list.
//
// If path points to a symlink, it copies the target file's contents into
// a new regular file in place of the symlink.
//
// This function also automatically remove every path in Paths from
// every single configuration context.
//
// # Behavior
//
//   - Regular files are untracked without toching disk contents.
//   - Symlinks are turned into regular files before untracking
//     to prevent dangling links.
//   - Sync all configuration context by removing untracked files across every context.
func (info *Info) RemoveTrackedFiles(paths []string) error {
	if len(paths) == 0 {
		return nil
	}

	cands, err := getCandidatesFrom(paths)
	if err != nil {
		return err
	}

	toRemove := make([]string, 0, len(paths))
	for _, path := range paths {
		canAdvance := true
		for _, cand := range cands.ByPath[path] {
			found, canAdvance := info.Paths[cand]
			if !canAdvance || found != path {
				continue
			}

			err = symlinkToRegularFile(found)
			switch {
			case errors.Is(err, ErrNotASymlink):
			case err == nil:
			default:
				return err
			}

			toRemove = append(toRemove, cand)
			delete(info.Paths, cand)
			break
		}
		if !canAdvance {
			return fmt.Errorf("%q not found within the tracking list", path)
		}
	}

	info.Tracking = info.currentlyTracking()
	err = info.syncAllRemovedFiles(toRemove)
	if err != nil {
		return err
	}

	return info.UpdateInfo()
}

func (info *Info) RemoveTrackedFile(path string) error {
	return info.RemoveTrackedFiles([]string{path})
}

func (info *Info) currentlyTracking() []string {
	toTrack := make([]string, len(info.Paths))
	var i int = 0
	for _, v := range info.Paths {
		toTrack[i] = v
		i++
	}
	return toTrack
}

func (info *Info) printTrackedList() error {
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	for _, track := range info.Tracking {
		_, err := fmt.Fprintf(writer, "%s\n", track)
		if err != nil {
			return err
		}
	}

	return nil
}

func (info *Info) printTrackedListLinked() error {
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	contextName := info.ActiveContext
	var contextPath string
	hasActiveContext := contextName != ""
	if hasActiveContext {
		contextPath = info.getContextPath(info.ActiveContext)
	}

	for targetRel, abs := range info.Paths {
		var target string
		if hasActiveContext {
			target = filepath.Join(contextPath, targetRel)
		} else {
			target = "no active link"
		}

		_, err := fmt.Fprintf(writer, "%s -> %s\n", abs, target)
		if err != nil {
			return err
		}
	}
	return nil
}

func (info *Info) printContextList() error {
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	for _, context := range info.Contexts {
		_, err := fmt.Fprintf(writer, "%s\n", context)
		if err != nil {
			return err
		}
	}
	return nil
}

// clean absolute path and ensure that it is a
func normalizePathToTrack(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}

	if cswitch_dir != "" && pathWithin(cswitch_dir, abs) {
		return "", fmt.Errorf("cannot track files inside cswitch directory %q", cswitch_dir)
	}

	if _, err := pathParts(abs); err != nil {
		return "", err
	}

	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}

	if info.IsDir() {
		return "", fmt.Errorf("cannot track directory %q", abs)
	}

	if info.Mode()&os.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return "", err
		}
		info, err = os.Stat(target)
		if err != nil {
			return "", err
		}
	}

	if !info.Mode().IsRegular() {
		return "", errors.New("only regular files can be tracked")
	}

	return abs, nil
}

func removalConfirmation(toRemove []string) bool {
	scanner := bufio.NewScanner(os.Stdin)
	for {

		fmt.Println("this will remove following contexts:", toRemove)
		fmt.Print("Are you sure you want to proceed? [y/n]: ")
		if !scanner.Scan() {
			return false
		}
		input := strings.ToLower(strings.TrimSpace(scanner.Text()))

		switch input {
		case "y", "yes":
			return true
		case "n", "no":
			return false
		default:
			fmt.Printf("Invalid input: %q please input a valid option\n", input)
		}
	}
}

func (info *Info) defaultContextOverrideConfirmation(newDefault string) bool {
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Printf("are you sure you want to override the default context %q with %q", info.DefaultContext, newDefault)
		if !scanner.Scan() {
			return false
		}
		input := strings.ToLower(strings.TrimSpace(scanner.Text()))

		switch input {
		case "y", "yes":
			return true
		case "n", "no":
			return false
		default:
			fmt.Printf("Invalid input: %q please input a valid option\n", input)
		}
	}
}

func (cmd *Command) HandleCmd(info *Info) error {
	if err := cmd.use(info); err != nil {
		return err
	}
	if err := cmd.track(info); err != nil {
		return err
	}
	if err := cmd.untrack(info); err != nil {
		return err
	}
	if err := cmd.create(info); err != nil {
		return err
	}
	if err := cmd.remove(info); err != nil {
		return err
	}
	if err := cmd.trackedList(info); err != nil {
		return err
	}
	if err := cmd.contextList(info); err != nil {
		return err
	}
	if err := cmd.useDefault(info); err != nil {
		return err
	}
	if err := cmd.setDefault(info); err != nil {
		return err
	}
	if err := cmd.showDefault(info); err != nil {
		return err
	}
	if err := cmd.currentActiveContext(info); err != nil {
		return err
	}
	return nil
}

func (cmd *Command) create(info *Info) error {
	if cmd.Create == nil {
		return nil
	}

	_, err := info.AddContext(cmd.Create.ContextName)
	return err
}

func (cmd *Command) remove(info *Info) error {
	if cmd.Remove == nil {
		cmd.Remove = cmd.Rm
	}

	if cmd.Remove == nil {
		return nil
	}

	if cmd.Remove.Recursive {
		if len(info.Contexts) == 0 {
			return nil
		}
		cmd.Remove.ToRemove = info.Contexts
		if removalConfirmation(info.Contexts) {
			return info.RemoveContexts(info.Contexts)
		} else {
			return nil
		}
	}

	if !removalConfirmation(cmd.Remove.ToRemove) {
		return nil
	}

	return info.RemoveContexts(cmd.Remove.ToRemove)
}

func (cmd *Command) track(info *Info) error {
	if cmd.Track == nil {
		return nil
	}

	toTrack := make([]string, 0, len(cmd.Track.Files))
	dirs, files, err := separateFilesFromDirs(cmd.Track.Files)
	if err != nil {
		return err
	}

	toTrack = append(toTrack, files...)
	flags := UnwrapDirsIgnoreAllHidden
	if cmd.Track.All {
		flags = 0
	}

	nestedFiles, err := unwrapDirs(dirs, flags)
	if err != nil {
		return err
	}

	toTrack = append(toTrack, nestedFiles...)
	if cmd.Track.IgnoreTracked {
		toTrack = info.getUntrackedFiles(toTrack)
	}

	return info.AddTrackedFiles(toTrack)
}

func (cmd *Command) untrack(info *Info) error {
	if cmd.UnTrack == nil {
		return nil
	}

	// NOTE: give warning for this later
	if cmd.UnTrack.Recursive {
		cmd.UnTrack.Files = info.Tracking
	}

	dirs, files, err := separateFilesFromDirs(cmd.UnTrack.Files)
	if err != nil {
		return err
	}

	nestedFiles, err := unwrapDirs(dirs, 0)
	if err != nil {
		return err
	}
	files = append(files, nestedFiles...)
	files, err = toAbs(files)
	if err != nil {
		return err
	}

	cmd.UnTrack.Files = files
	if cmd.UnTrack.IgnoreUntracked {
		cmd.UnTrack.Files = info.getTrackedFiles(cmd.UnTrack.Files)
	}
	return info.RemoveTrackedFiles(cmd.UnTrack.Files)
}

func (cmd *Command) use(info *Info) error {
	if cmd.Use == nil {
		return nil
	}
	return info.UseContext(cmd.Use.To)
}

func (cmd *Command) trackedList(info *Info) error {
	if cmd.TrackedList == nil {
		return nil
	}

	if cmd.TrackedList.ShowLinks {
		return info.printTrackedListLinked()
	}

	return info.printTrackedList()
}

func (cmd *Command) contextList(info *Info) error {
	if cmd.ContextList == nil {
		return nil
	}

	return info.printContextList()
}

func (cmd *Command) setDefault(info *Info) error {
	if cmd.SetDefault == nil {
		return nil
	}

	if info.DefaultContext != "" {
		if !info.defaultContextOverrideConfirmation(cmd.SetDefault.ContextName) {
			return nil
		}
	}
	return info.SetDefaultContext(cmd.SetDefault.ContextName)
}

func (cmd *Command) useDefault(info *Info) error {
	if cmd.UseDefault == nil {
		return nil
	}

	if info.DefaultContext == "" {
		return errors.New("default context not set")
	}

	return info.UseDefaultContext()
}

func (cmd *Command) showDefault(info *Info) error {
	if cmd.ShowDefault == nil {
		return nil
	}

	if info.DefaultContext == "" {
		fmt.Println("Default context not set")
		return nil
	}

	fmt.Println(info.DefaultContext)
	return nil
}

func (cmd *Command) currentActiveContext(info *Info) error {
	if cmd.CurrentActive == nil {
		return nil
	}
	if info.ActiveContext == "" {
		fmt.Println("no active context")
		return nil
	}
	fmt.Println(info.ActiveContext)
	return nil
}
