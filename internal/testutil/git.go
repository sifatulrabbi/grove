package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// RequireGit skips the test if a git binary is not on PATH.
func RequireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

// RunGit runs git as integration-test fixture setup (independent of the
// package under test) with cmd.Dir set to dir, and fails the test
// immediately on a nonzero exit.
func RunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("testutil: git %v (dir=%s): %v\n%s", args, dir, err, out)
	}
	return string(out)
}

// InitGitRepo creates a git repository at dir with a single commit on branch
// "main", so HEAD exists (required by e.g. `git worktree add -b`).
func InitGitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("testutil: mkdir %s: %v", dir, err)
	}
	RunGit(t, dir, "-c", "init.defaultBranch=main", "init", "-q")
	RunGit(t, dir, "config", "user.email", "grove-test@example.com")
	RunGit(t, dir, "config", "user.name", "grove test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatalf("testutil: seed README: %v", err)
	}
	RunGit(t, dir, "add", "README.md")
	RunGit(t, dir, "commit", "-q", "-m", "init")
}
