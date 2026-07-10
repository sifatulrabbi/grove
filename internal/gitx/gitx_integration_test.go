package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// These tests exercise gitx against a real git binary and real repositories,
// per the project's testing strategy of using real fixtures for
// filesystem/git behaviour rather than mocking git itself. Fixture repos are
// created under the module's .tmp/ directory via testutil.ItestDir, except
// where a test specifically needs a location outside of any git repository
// (see TestRepoRootOutsideRepo). None of these tests call t.Parallel(),
// since several use t.Chdir/t.Setenv which are incompatible with it.

func canon(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", p, err)
	}
	return r
}

func TestRepoRootAtRoot(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	t.Chdir(repo)
	got, err := RepoRoot()
	if err != nil {
		t.Fatalf("RepoRoot() error = %v", err)
	}
	if canon(t, got) != canon(t, repo) {
		t.Errorf("RepoRoot() = %q, want %q", got, repo)
	}
}

func TestRepoRootFromNestedSubdir(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	nested := filepath.Join(repo, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Chdir(nested)
	got, err := RepoRoot()
	if err != nil {
		t.Fatalf("RepoRoot() error = %v", err)
	}
	if canon(t, got) != canon(t, repo) {
		t.Errorf("RepoRoot() from nested subdir = %q, want %q", got, repo)
	}
}

func TestRepoRootOutsideRepo(t *testing.T) {
	testutil.RequireGit(t)
	// Deliberately NOT under the module's .tmp/: this repository is itself a
	// git repo (even with no commits yet), so anything nested under .tmp/
	// would resolve to its root. This test needs a location outside of any
	// git repository, so it uses the OS temp dir instead of the shared
	// .tmp/ fixture root.
	dir := t.TempDir()
	t.Chdir(dir)

	if _, err := RepoRoot(); err == nil {
		t.Fatal("RepoRoot() error = nil, want error outside a git repository")
	}
}

func TestRepoRootGitMissing(t *testing.T) {
	t.Setenv("PATH", "")
	if _, err := RepoRoot(); err == nil {
		t.Fatal("RepoRoot() error = nil, want error when git is not installed")
	}
}

func TestInit(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	target := filepath.Join(dir, "newrepo")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Init(target); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if info, err := os.Stat(filepath.Join(target, ".git")); err != nil || !info.IsDir() {
		t.Errorf(".git directory not created by Init(): %v", err)
	}

	t.Chdir(target)
	root, err := RepoRoot()
	if err != nil {
		t.Fatalf("RepoRoot() after Init() error = %v", err)
	}
	if canon(t, root) != canon(t, target) {
		t.Errorf("RepoRoot() after Init() = %q, want %q", root, target)
	}
}

func TestBranchExists(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	testutil.RunGit(t, repo, "branch", "feature-x")

	if ok, err := BranchExists(repo, "feature-x"); err != nil || !ok {
		t.Errorf("BranchExists(feature-x) = %v, %v, want true, nil", ok, err)
	}
	if ok, err := BranchExists(repo, "does-not-exist"); err != nil || ok {
		t.Errorf("BranchExists(does-not-exist) = %v, %v, want false, nil", ok, err)
	}
}

func TestBranchExistsGitMissing(t *testing.T) {
	t.Setenv("PATH", "")
	if _, err := BranchExists("/nonexistent", "main"); err == nil {
		t.Fatal("BranchExists() error = nil, want error when git is not installed")
	}
}

func TestAddWorktreeNewBranch(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(dir, "repo.worktrees", "feature-y")

	if err := AddWorktree(repo, wt, "feature-y", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, "README.md")); err != nil {
		t.Errorf("worktree missing checked-out files: %v", err)
	}
	if ok, err := BranchExists(repo, "feature-y"); err != nil || !ok {
		t.Errorf("branch feature-y should exist after AddWorktree, got %v, %v", ok, err)
	}
	if ok, err := IsRegisteredWorktree(repo, wt); err != nil || !ok {
		t.Errorf("IsRegisteredWorktree = %v, %v, want true, nil", ok, err)
	}
}

func TestAddWorktreeExistingBranch(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	testutil.RunGit(t, repo, "branch", "existing-branch")
	wt := filepath.Join(dir, "repo.worktrees", "existing-branch")

	if err := AddWorktree(repo, wt, "existing-branch", false); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, "README.md")); err != nil {
		t.Errorf("worktree missing checked-out files: %v", err)
	}
}

func TestAddWorktreeNotARepo(t *testing.T) {
	testutil.RequireGit(t)
	// Deliberately outside .tmp/: this repository itself is a git repo (even
	// with no commits), so a plain subdirectory under .tmp/ would still
	// resolve to it as an ancestor and this test would exercise the wrong
	// path. Use the OS temp dir instead, which is guaranteed repo-free.
	dir := t.TempDir()
	notRepo := filepath.Join(dir, "not-a-repo")
	if err := os.MkdirAll(notRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(dir, "wt")

	if err := AddWorktree(notRepo, wt, "feature", true); err == nil {
		t.Fatal("AddWorktree() error = nil, want error when root is not a git repo")
	}
}

func TestIsRegisteredWorktreeFalseForUnrelatedDir(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	other := filepath.Join(dir, "unrelated")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	if ok, err := IsRegisteredWorktree(repo, other); err != nil || ok {
		t.Errorf("IsRegisteredWorktree(unrelated) = %v, %v, want false, nil", ok, err)
	}
}

func TestIsRegisteredWorktreeNonExistentPath(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	// The worktree dir does not exist yet (as on a first run, before
	// AddWorktree creates it) -- exercises the canonical() fallback path for
	// paths that can't be resolved via EvalSymlinks.
	target := filepath.Join(dir, "repo.worktrees", "not-yet-created")
	if ok, err := IsRegisteredWorktree(repo, target); err != nil || ok {
		t.Errorf("IsRegisteredWorktree(not-yet-created) = %v, %v, want false, nil", ok, err)
	}
}

func TestWorktreeList(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(dir, "repo.worktrees", "listed")
	if err := AddWorktree(repo, wt, "listed", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}

	paths, err := WorktreeList(repo)
	if err != nil {
		t.Fatalf("WorktreeList() error = %v", err)
	}
	if len(paths) != 2 { // the repo itself, plus the new worktree
		t.Fatalf("WorktreeList() = %v, want 2 entries", paths)
	}
	found := false
	for _, p := range paths {
		if canon(t, p) == canon(t, wt) {
			found = true
		}
	}
	if !found {
		t.Errorf("WorktreeList() = %v, want it to include %q", paths, wt)
	}
}
