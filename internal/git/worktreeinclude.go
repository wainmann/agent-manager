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

// submoduleMode is the file mode git gives a submodule's entry in the index.
const submoduleMode = "160000"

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
	files, err = d.dropBlocked(dest, files)
	if err != nil {
		return err
	}
	files, err = d.ignoredPaths(dest, files)
	if err != nil {
		return err
	}
	var links, others []string
	for _, file := range files {
		if innerLink(main, file) != "" {
			links = append(links, file)
		} else {
			others = append(others, file)
		}
	}
	if err := copyAll(main, dest, others); err != nil {
		return err
	}
	left, err := recreateLinks(main, dest, links)
	if err != nil {
		return err
	}
	return copyAll(main, dest, left)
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

// dropBlocked leaves out files whose path leads through a symlink, a plain
// file or a submodule in dest: git check-ignore refuses its whole list over
// one of them, and a copy would follow the symlink or find no directory.
func (d *Driver) dropBlocked(dest string, files []string) ([]string, error) {
	tracked, err := d.run(dest, "ls-files", "-z", "--stage")
	if err != nil {
		return nil, err
	}
	submodules := map[string]bool{}
	for _, entry := range splitNul(tracked) {
		if mode, name, _ := strings.Cut(entry, "\t"); strings.HasPrefix(mode, submoduleMode) {
			submodules[name] = true
		}
	}
	return slices.DeleteFunc(files, func(file string) bool {
		for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
			info, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(dir)))
			if submodules[dir] || (err == nil && !info.IsDir()) {
				return true
			}
		}
		return false
	}), nil
}

// innerLink returns the target of a relative symlink that stays inside the
// checkout, and "" for any other file.
func innerLink(main, file string) string {
	target, err := os.Readlink(filepath.Join(main, filepath.FromSlash(file)))
	// On Windows filepath.IsAbs misses \dir, a path from the drive's root.
	if err != nil || path.IsAbs(filepath.ToSlash(target)) || !filepath.IsLocal(filepath.Join(filepath.Dir(file), target)) {
		return ""
	}
	return target
}

// recreateLinks makes each link in dest once its target is there, and returns
// the ones it could not. node_modules needs the links: a program started
// through one loads its files from beside the target.
func recreateLinks(main, dest string, links []string) ([]string, error) {
	// Unlike os.Stat, a Root follows no symlink tracked in dest out of it.
	worktree, err := os.OpenRoot(dest)
	if err != nil {
		return nil, err
	}
	defer worktree.Close()
	// One link can lead through another, so go round until a round adds none.
	for {
		var left []string
		for _, file := range links {
			target, dir := innerLink(main, file), filepath.Dir(file)
			if _, err := worktree.Stat(filepath.Join(dir, target)); err != nil {
				left = append(left, file)
				continue
			}
			if err := worktree.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("link %s listed in %s: %w", file, includeFile, err)
			}
			// Windows refuses links to a user without the right to make them.
			if err := worktree.Symlink(target, file); err != nil {
				left = append(left, file)
			}
		}
		if len(left) == len(links) {
			return left, nil
		}
		links = left
	}
}

func copyAll(main, dest string, files []string) error {
	for _, file := range files {
		if err := copyNew(main, dest, filepath.FromSlash(file)); err != nil {
			return fmt.Errorf("copy %s listed in %s: %w", file, includeFile, err)
		}
	}
	return nil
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
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	// Owner-only: the directories and group that may keep the original private do not carry over.
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()&0o700)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
