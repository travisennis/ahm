package ahm

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newGitRepo creates a new git repository for testing.
func newGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			t.Skip("git not available")
		}
		t.Fatal(err)
	}
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	git(t, root, "config", "user.name", "Test User")
	git(t, root, "config", "user.email", "test@example.com")
	return root
}

// writeAHMConfig writes a minimal .ahm/config.json.
func writeAHMConfig(t *testing.T, root string) {
	t.Helper()
	writeFile(t, filepath.Join(root, ".ahm", "config.json"), `{
  "version": "test",
  "strict_acceptance": false,
  "files": {}
}
`)
}

func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmdArgs := append([]string{"-C", root}, args...)
	cmd := exec.Command("git", cmdArgs...) // #nosec G204 // tests run git with explicit test arguments in a temp repo.
	cmd.Env = cleanGitEnvironment()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func TestGitWorktreePathsListsEveryCheckout(t *testing.T) {
	root := newGitRepo(t)
	writeFile(t, filepath.Join(root, "README.md"), "# Repository\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "initial")
	linked := filepath.Join(t.TempDir(), "linked")
	git(t, root, "worktree", "add", "-q", "-b", "linked", linked)

	paths, err := gitWorktreePaths(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("gitWorktreePaths = %v, want the main and linked checkouts", paths)
	}
	if !sameDirectory(paths[0], root) {
		t.Errorf("paths[0] = %q, want the main checkout %q", paths[0], root)
	}
	if !sameDirectory(paths[1], linked) {
		t.Errorf("paths[1] = %q, want the linked checkout %q", paths[1], linked)
	}
}

func TestGitCommandsIgnoreInheritedRepositoryLocationEnvironment(t *testing.T) {
	root := newGitRepo(t)
	bogus := filepath.Join(t.TempDir(), "host-repository")
	for _, name := range gitRepositoryEnvironment {
		t.Setenv(name, bogus)
	}

	git(t, root, "status", "--short")
	info := readGitContext(root)
	if !info.Available || info.Error != "" {
		t.Fatalf("readGitContext() = %#v, want available Git context without error", info)
	}
}

// TestGitCommandEnvironmentTakesNoOptionalLock pins the setting that keeps an
// ahm Git subprocess from rewriting .git/index while refreshing its own stat
// cache, and that a caller-set value cannot shadow it with a second entry: the
// lookup order of duplicate variables is not portable.
func TestGitCommandEnvironmentTakesNoOptionalLock(t *testing.T) {
	t.Setenv(gitOptionalLocksEnvVar, "1")

	seen := 0
	for _, entry := range gitCommandEnvironment() {
		name, value, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(name, gitOptionalLocksEnvVar) {
			continue
		}
		seen++
		if value != "0" {
			t.Errorf("%s = %q, want 0", gitOptionalLocksEnvVar, value)
		}
	}
	if seen != 1 {
		t.Errorf("gitCommandEnvironment() carries %d %s entries, want exactly 1", seen, gitOptionalLocksEnvVar)
	}
}
