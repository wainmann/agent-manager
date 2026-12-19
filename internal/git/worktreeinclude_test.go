package git

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/testenv"
)

// includeRepo commits a .gitignore, with a .worktreeinclude beside it.
func includeRepo(t *testing.T, ignore, include string) (*Driver, string) {
	t.Helper()
	driver, dir := testRepo(t)
	write(t, dir, ".gitignore", ignore)
	write(t, dir, ".worktreeinclude", include)
	commit(t, dir, "seed")
	return driver, dir
}

func writeIn(t *testing.T, dir, name, content string) {
	t.Helper()
	testenv.Must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
	write(t, dir, name, content)
}

func exists(t *testing.T, dir, name string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func TestAddWorktreeCopiesIncludedFiles(t *testing.T) {
	driver, dir := includeRepo(t,
		".env*\nsecrets/\nnode_modules/\nvendor/\n.claude/\nbcache/\n",
		"# local files\r\n.env*\r\n!.env.skip\r\nsecrets/*.json\r\n/vendor/**/config.json\r\n**/.claude/skills/*.md\r\n[!a]cache/*.json\r\nplain.txt\r\ntracked.txt\r\n")
	write(t, dir, "tracked.txt", "committed")
	// git creates secrets/ in the new worktree for this one, open to everyone.
	writeIn(t, dir, "secrets/README", "committed")
	gitIn(t, dir, "add", "-f", "secrets/README")
	commit(t, dir, "tracked")
	write(t, dir, "tracked.txt", "edited in the main checkout")
	for _, name := range []string{
		".env", ".env.skip", "api/.env", "secrets/key.json", "secrets/note.txt", "vendor/a/config.json",
		"tools/.claude/skills/x.md", "bcache/c.json", "node_modules/pkg/.env", "plain.txt", "other.log",
	} {
		writeIn(t, dir, name, "from main: "+name)
	}
	testenv.Must(t, os.Chmod(filepath.Join(dir, ".env"), 0o600))
	testenv.Must(t, os.Chmod(filepath.Join(dir, "secrets"), 0o700))
	for _, name := range []string{"secrets/key.json", "api/.env"} {
		testenv.Must(t, os.Chmod(filepath.Join(dir, name), 0o644))
	}
	testenv.Must(t, os.Chmod(filepath.Join(dir, "api"), 0o755))
	testenv.Must(t, os.Chmod(dir, 0o755))

	path, branch, err := driver.AddWorktree(dir, "feat", "")
	testenv.Must(t, err)
	for _, name := range []string{".env", "api/.env", "secrets/key.json", "vendor/a/config.json", "tools/.claude/skills/x.md", "bcache/c.json"} {
		got, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || string(got) != "from main: "+name {
			t.Errorf("%s = %q, %v; want the main checkout's copy", name, got, err)
		}
	}
	for _, name := range []string{".env.skip", "secrets/note.txt", "node_modules", "plain.txt", "other.log"} {
		if exists(t, path, name) {
			t.Errorf("%s should not be copied", name)
		}
	}
	if got, err := os.ReadFile(filepath.Join(path, "tracked.txt")); err != nil || string(got) != "committed" {
		t.Errorf("tracked.txt = %q, %v; want the branch's version", got, err)
	}
	if runtime.GOOS != "windows" {
		for name, want := range map[string]os.FileMode{".env": 0o600, "secrets/key.json": 0o600, "api/.env": 0o644} {
			info, err := os.Stat(filepath.Join(path, name))
			testenv.Must(t, err)
			if info.Mode().Perm() != want {
				t.Errorf("%s mode = %v, want %v", name, info.Mode().Perm(), want)
			}
		}
	}

	nested, _, err := driver.AddWorktree(path, "nested", "")
	testenv.Must(t, err)
	if !exists(t, nested, "secrets/key.json") {
		t.Error("a worktree made from a worktree should copy from the main checkout")
	}

	removed, err := driver.RemoveWorktreeIfClean(dir, path, branch, "")
	if err != nil || !removed {
		t.Errorf("copied files should not keep a worktree from being removed: removed=%v err=%v", removed, err)
	}
}

func TestAddWorktreeWithEmptyIncludeCopiesNothing(t *testing.T) {
	driver, dir := includeRepo(t, ".env\n", "")
	write(t, dir, ".env", "secret")
	path, _, err := driver.AddWorktree(dir, "feat", "")
	testenv.Must(t, err)
	if exists(t, path, ".env") {
		t.Fatal("an empty .worktreeinclude should copy nothing")
	}
}

// The base can lack an ignore rule the main checkout's branch added.
func TestAddWorktreeSkipsFilesTheNewWorktreeWouldTrack(t *testing.T) {
	driver, dir := testRepo(t)
	write(t, dir, "a.txt", "x")
	commit(t, dir, "seed")
	gitIn(t, dir, "checkout", "-q", "-b", "topic")
	write(t, dir, ".gitignore", ".env\n")
	write(t, dir, ".worktreeinclude", ".env\n")
	commit(t, dir, "ignore .env")
	write(t, dir, ".env", "secret")

	path, _, err := driver.AddWorktree(dir, "feat", "main")
	testenv.Must(t, err)
	if exists(t, path, ".env") {
		t.Fatal(".env would show as untracked in the new worktree, so it should not be copied")
	}
}

// git check-ignore refuses its whole list over one path beyond a symlink.
func TestAddWorktreeSkipsFilesBehindASymlinkTheBaseTracks(t *testing.T) {
	driver, dir := includeRepo(t, ".env\n", ".env\n")
	writeIn(t, dir, "real/a.txt", "x")
	if err := os.Symlink("real", filepath.Join(dir, "cfg")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	commit(t, dir, "cfg is a symlink")
	gitIn(t, dir, "checkout", "-q", "-b", "topic")
	testenv.Must(t, os.Remove(filepath.Join(dir, "cfg")))
	writeIn(t, dir, "cfg/a.txt", "x")
	commit(t, dir, "cfg is a directory")
	write(t, dir, ".env", "secret")
	writeIn(t, dir, "cfg/.env", "secret")

	path, _, err := driver.AddWorktree(dir, "feat", "main")
	testenv.Must(t, err)
	if !exists(t, path, ".env") {
		t.Error("one file behind a symlink should not keep the others from being copied")
	}
	if exists(t, path, "real/.env") {
		t.Error("a copy should not be written through a symlink")
	}
}

func TestAddWorktreeFromBareRepoWithoutMainCheckout(t *testing.T) {
	driver, dir := includeRepo(t, ".env\n", ".env\n")
	bare := filepath.Join(t.TempDir(), "repo.git")
	gitIn(t, dir, "clone", "-q", "--bare", dir, bare)
	checkout := filepath.Join(t.TempDir(), "checkout")
	gitIn(t, bare, "worktree", "add", "-q", checkout, "main")
	write(t, checkout, ".env", "secret")

	path, _, err := driver.AddWorktree(checkout, "feat", "")
	testenv.Must(t, err)
	if !exists(t, path, ".env") {
		t.Fatal("a bare repo has no main checkout, so the session's own should be used")
	}
}

func TestAddWorktreeRollsBackWhenIncludedFileCannotBeCopied(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs file permissions that deny the owner")
	}
	driver, dir := includeRepo(t, ".env\n", ".env\n")
	write(t, dir, ".env", "secret")
	testenv.Must(t, os.Chmod(filepath.Join(dir, ".env"), 0))

	_, _, err := driver.AddWorktree(dir, "feat", "")
	if err == nil || !strings.Contains(err.Error(), ".worktreeinclude") {
		t.Fatalf("err = %v, want one that names .worktreeinclude", err)
	}
	wantPath, branch := worktreePlacement(dir, "feat")
	if _, statErr := os.Stat(wantPath); !os.IsNotExist(statErr) {
		t.Fatalf("worktree left behind at %s", wantPath)
	}
	if _, err := driver.run(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		t.Fatal("branch left behind")
	}
}
