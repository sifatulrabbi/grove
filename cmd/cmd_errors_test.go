package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// Deeper error-path coverage for the command layer: config-load failures and
// filesystem permission errors that the happy-path matrix in cmd_test.go
// doesn't reach. Permission-based cases are skipped when running as root,
// since permission bits aren't enforced there.

func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission bits are not enforced when running as root")
	}
}

func TestNewConfigLoadErrorPropagates(t *testing.T) {
	// With neither XDG_CONFIG_HOME nor HOME set, config.DefaultPath() (and
	// so config.Load()) cannot resolve a path at all.
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")

	_, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err == nil {
		t.Fatal("grove new error = nil, want error when config cannot be loaded")
	}
}

func TestNewExistingTargetIsFileErrors(t *testing.T) {
	home := fakeHome(t)
	target := filepath.Join(home, "projects", "myapp")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err == nil {
		t.Fatal("grove new error = nil, want error when the target path is an existing file")
	}
	if !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("error = %v, want it to mention 'not a directory'", err)
	}
}

func TestNewExistingTargetUnreadableErrors(t *testing.T) {
	skipIfRoot(t)
	home := fakeHome(t)
	target := filepath.Join(home, "projects", "myapp")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	// Stat(target) only needs search permission on the parent, but
	// ReadDir(target) needs read+execute on target itself.
	if err := os.Chmod(target, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(target, 0o755) })

	_, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err == nil {
		t.Fatal("grove new error = nil, want error when the existing target can't be read")
	}
}

func TestNewMkdirAllFailureErrors(t *testing.T) {
	skipIfRoot(t)
	home := fakeHome(t)
	projectsDir := filepath.Join(home, "projects")
	if err := os.MkdirAll(projectsDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(projectsDir, 0o755) })

	_, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err == nil {
		t.Fatal("grove new error = nil, want error when the target can't be created")
	}
	if !strings.Contains(err.Error(), "cannot create") {
		t.Errorf("error = %v, want it to mention 'cannot create'", err)
	}
}

func TestNewGitInitFailureErrors(t *testing.T) {
	fakeHome(t)
	t.Setenv("PATH", "")

	_, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err == nil {
		t.Fatal("grove new error = nil, want error when git is not installed")
	}
}

func TestWorktreeConfigLoadErrorPropagates(t *testing.T) {
	testutil.RequireGit(t)
	repo := filepath.Join(testutil.ItestDir(t), "repo")
	testutil.InitGitRepo(t, repo)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree", "--new", "feature"})
	if err == nil {
		t.Fatal("grove worktree --new error = nil, want error when config cannot be loaded")
	}
}

func TestWorktreeAddWorktreeFailureErrors(t *testing.T) {
	skipIfRoot(t)
	_, repo := fixtureRepo(t)

	worktreesParent := filepath.Join(repo, ".worktrees")
	if err := os.MkdirAll(worktreesParent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(worktreesParent, 0o755) })

	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"worktree", "--new", "feature"})
	if err == nil {
		t.Fatal("grove worktree --new error = nil, want error when git can't create the worktree dir")
	}
}

func TestWorktreeCopyMatchingFailureErrors(t *testing.T) {
	skipIfRoot(t)
	_, repo := fixtureRepo(t)
	envPath := filepath.Join(repo, ".env")
	if err := os.Chmod(envPath, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(envPath, 0o644) })

	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"worktree", "--new", "feature"})
	if err == nil {
		t.Fatal("grove worktree --new error = nil, want error when a matched source file can't be read")
	}
}

func TestWorktreeCreateDirsCollisionErrors(t *testing.T) {
	home, repo := fixtureRepo(t)
	writeConfig(t, home, `
copy_patterns = [".planning"]
create_dirs   = [".planning"]
`)
	// A plain file named ".planning" at the repo root will be copied into
	// the worktree root as a file (copy_patterns matches it, and skipDirs
	// only excludes directories during the source scan). create_dirs then
	// tries to mkdir a directory at that same path afterward, which must
	// fail because a file already occupies it.
	if err := os.WriteFile(filepath.Join(repo, ".planning"), []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"worktree", "--new", "feature"})
	if err == nil {
		t.Fatal("grove worktree --new error = nil, want error when create_dirs collides with a copied file")
	}
	if !strings.Contains(err.Error(), "cannot create") {
		t.Errorf("error = %v, want it to mention 'cannot create'", err)
	}
}

func TestWorktreeTmuxCreateSessionFailureErrors(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	ft.Fail(t, 1)
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree", "--new", "feature", "--tmux"})
	if err == nil {
		t.Fatal("grove worktree --new --tmux error = nil, want error when tmux new-session fails")
	}
}
