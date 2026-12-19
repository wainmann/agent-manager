package git

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// includeFile is Claude Code's convention, so one list serves every tool:
// https://code.claude.com/docs/en/worktrees
const includeFile = ".worktreeinclude"

// copyIncluded copies the untracked files the main checkout's
// .worktreeinclude lists into the new worktree at dest. Only files the new
// worktree ignores are copied, so none of them shows as untracked there.
func (d *Driver) copyIncluded(root, dest string) error {
	main, err := d.mainCheckout(root)
	if err != nil {
		return err
	}
	include := filepath.Join(main, includeFile)
	patterns, err := os.ReadFile(include)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	listed, err := d.run(main, "ls-files", "-z", "--others", "--ignored", "--exclude-from="+include)
	if err != nil {
		return err
	}
	files, err := d.dropUnreached(main, string(patterns), splitNul(listed))
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(file string) bool { return behindSymlink(dest, file) })
	files, err = d.ignoredPaths(dest, files)
	if err != nil {
		return err
	}
	for _, file := range files {
		name := filepath.FromSlash(file)
		if err := copyNew(main, dest, name); err != nil {
			return fmt.Errorf("copy %s listed in %s: %w", file, includeFile, err)
		}
	}
	return nil
}

// mainCheckout is the repo's main worktree, or root itself where git names
// a directory without a checkout: a bare repo, or a submodule's git dir.
func (d *Driver) mainCheckout(root string) (string, error) {
	worktrees, err := d.Worktrees(root)
	if err != nil {
		return "", err
	}
	main := worktrees[0].Root
	inside, err := d.run(main, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return "", err
	}
	if inside != "true" {
		return root, nil
	}
	return main, nil
}

// dropUnreached leaves out files inside a directory ignored as a whole
// unless a pattern names that directory, as Claude Code does: ".env" must
// not bring node_modules/pkg/.env along and leave a partial node_modules.
func (d *Driver) dropUnreached(main, patterns string, files []string) ([]string, error) {
	var dirs []string
	seen := map[string]bool{}
	for _, file := range files {
		for dir := path.Dir(file); dir != "." && !seen[dir]; dir = path.Dir(dir) {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	ignored, err := d.ignoredPaths(main, dirs)
	if err != nil {
		return nil, err
	}
	reached := map[string]bool{}
	for _, dir := range ignored {
		reached[dir] = patternsReach(patterns, dir)
	}
	var kept []string
	for _, file := range files {
		top := ""
		for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
			if _, ok := reached[dir]; ok {
				top = dir
			}
		}
		if top == "" || reached[top] {
			kept = append(kept, file)
		}
	}
	return kept, nil
}

// patternsReach reports whether a gitignore-style pattern names dir or a
// path through it.
func patternsReach(patterns, dir string) bool {
	names := strings.Split(dir, "/")
	for _, line := range strings.Split(patterns, "\n") {
		pattern := strings.TrimSuffix(strings.TrimRight(line, " \r"), "/")
		if pattern == "" || pattern[0] == '#' || pattern[0] == '!' {
			continue
		}
		anchored := strings.Contains(pattern, "/")
		parts := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
		if parts[0] == "**" && len(parts) > 1 {
			anchored, parts = false, parts[1:]
		}
		if anchored && leadsInto(parts, names) {
			return true
		}
		for _, name := range names {
			if !anchored && matchName(parts[0], name) {
				return true
			}
		}
	}
	return false
}

func leadsInto(parts, names []string) bool {
	for i := range min(len(parts), len(names)) {
		if parts[i] == "**" {
			return true
		}
		if !matchName(parts[i], names[i]) {
			return false
		}
	}
	return true
}

func matchName(pattern, name string) bool {
	// gitignore negates a bracket with ! where path.Match takes ^.
	ok, err := path.Match(strings.ReplaceAll(pattern, "[!", "[^"), name)
	return ok && err == nil
}

// ignoredPaths returns the paths git ignores in dir, tracked ones left out.
func (d *Driver) ignoredPaths(dir string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out, err := d.runInput(dir, strings.Join(paths, "\x00")+"\x00", "check-ignore", "-z", "--stdin")
	// check-ignore exits 1 when nothing is ignored; anything else is a real failure.
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return nil, nil
	}
	return splitNul(out), err
}

func splitNul(out string) []string {
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
}

// behindSymlink reports whether a directory on file's path is a symlink in
// dest. git check-ignore refuses such a path, and a copy would follow it.
func behindSymlink(dest, file string) bool {
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		info, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(dir)))
		if err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// privateMode is a file's permissions without those of users its directories
// keep out: the worktree's own directories can be open to everyone.
func privateMode(main, name string, mode fs.FileMode) (fs.FileMode, error) {
	for dir := filepath.Dir(name); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(filepath.Join(main, dir))
		if err != nil {
			return 0, err
		}
		if info.Mode()&0o010 == 0 {
			mode &^= 0o070
		}
		if info.Mode()&0o001 == 0 {
			mode &^= 0o007
		}
		if dir == "." {
			return mode, nil
		}
	}
}

// copyNew copies one regular file. A file already in the worktree, such as
// one a post-checkout hook wrote, stays.
func copyNew(main, dest, name string) error {
	source, target := filepath.Join(main, name), filepath.Join(dest, name)
	info, err := os.Stat(source)
	if errors.Is(err, fs.ErrNotExist) {
		// A dangling symlink, or a file deleted since it was listed.
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	mode, err := privateMode(main, name, info.Mode().Perm())
	if err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
