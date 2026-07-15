package gitx

import (
	"os"
	"path/filepath"
	"strings"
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

// ---------------------------------------------------------------------------
// MainRepoRoot
// ---------------------------------------------------------------------------

func TestMainRepoRootAtRoot(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	t.Chdir(repo)
	got, err := MainRepoRoot()
	if err != nil {
		t.Fatalf("MainRepoRoot() error = %v", err)
	}
	if canon(t, got) != canon(t, repo) {
		t.Errorf("MainRepoRoot() = %q, want %q", got, repo)
	}
}

func TestMainRepoRootFromNestedSubdir(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	nested := filepath.Join(repo, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Chdir(nested)
	got, err := MainRepoRoot()
	if err != nil {
		t.Fatalf("MainRepoRoot() error = %v", err)
	}
	// From a subdirectory git reports the common dir as a relative path
	// ("../../../.git"); MainRepoRoot must still resolve to the repo root.
	if canon(t, got) != canon(t, repo) {
		t.Errorf("MainRepoRoot() from nested subdir = %q, want %q", got, repo)
	}
}

// TestMainRepoRootFromWorktree is the core regression guard for the worktree
// root-resolution bug: from inside a linked worktree, RepoRoot
// (--show-toplevel) returns the worktree's own toplevel, but MainRepoRoot must
// resolve to the MAIN repository. It also asserts the worktree's .git is a
// *file* (a gitdir pointer), proving this is genuinely a linked worktree --
// the exact case the fix exists for.
func TestMainRepoRootFromWorktree(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(repo, ".worktrees", "feature")
	if err := AddWorktree(repo, wt, "feature", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}

	// The worktree's own .git must be a file, not a directory -- otherwise this
	// test would not be exercising the linked-worktree case at all.
	info, err := os.Lstat(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatalf("Lstat(worktree .git): %v", err)
	}
	if info.IsDir() {
		t.Fatal("worktree .git is a directory, want a file (gitdir pointer) for this test to be meaningful")
	}

	t.Chdir(wt)
	got, err := MainRepoRoot()
	if err != nil {
		t.Fatalf("MainRepoRoot(from worktree) error = %v", err)
	}
	if canon(t, got) != canon(t, repo) {
		t.Errorf("MainRepoRoot() from inside a linked worktree = %q, want the main repo %q", got, repo)
	}

	// Sanity: RepoRoot from the same cwd returns the worktree itself, confirming
	// the two helpers genuinely diverge inside a linked worktree (so the fix is
	// load-bearing, not a no-op).
	rr, err := RepoRoot()
	if err != nil {
		t.Fatalf("RepoRoot(from worktree) error = %v", err)
	}
	if canon(t, rr) != canon(t, wt) {
		t.Errorf("RepoRoot() from worktree = %q, want the worktree toplevel %q", rr, wt)
	}
}

func TestMainRepoRootAtFromAbsorbedSubmodule(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	source := filepath.Join(dir, "source")
	superproject := filepath.Join(dir, "superproject")
	testutil.InitGitRepo(t, source)
	testutil.InitGitRepo(t, superproject)
	testutil.RunGit(t, superproject, "-c", "protocol.file.allow=always", "submodule", "add", "-q", source, "modules/child")
	submodule := filepath.Join(superproject, "modules", "child")

	info, err := os.Lstat(filepath.Join(submodule, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDir() {
		t.Fatal("submodule .git is a directory, want an absorbed gitdir pointer")
	}

	if err := os.Mkdir(filepath.Join(submodule, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := MainRepoRootAt(filepath.Join(submodule, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	if canon(t, got) != canon(t, submodule) {
		t.Errorf("MainRepoRootAt() from submodule = %q, want %q", got, submodule)
	}

	worktree := filepath.Join(submodule, ".worktrees", "child-feature")
	if err := AddWorktree(submodule, worktree, "child-feature", true); err != nil {
		t.Fatal(err)
	}
	got, err = MainRepoRootAt(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if canon(t, got) != canon(t, submodule) {
		t.Errorf("MainRepoRootAt() from submodule worktree = %q, want %q", got, submodule)
	}
}

func TestMainRepoRootOutsideRepo(t *testing.T) {
	testutil.RequireGit(t)
	// See TestRepoRootOutsideRepo: use the OS temp dir, guaranteed repo-free.
	dir := t.TempDir()
	t.Chdir(dir)

	if _, err := MainRepoRoot(); err == nil {
		t.Fatal("MainRepoRoot() error = nil, want error outside a git repository")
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

// ---------------------------------------------------------------------------
// RemoveWorktree / DeleteBranch
// ---------------------------------------------------------------------------

func TestRemoveWorktreeClean(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(repo, ".worktrees", "feature")
	if err := AddWorktree(repo, wt, "feature", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}

	if err := RemoveWorktree(repo, wt, false); err != nil {
		t.Fatalf("RemoveWorktree() error = %v", err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree dir still present after RemoveWorktree: err=%v", err)
	}
	if ok, err := IsRegisteredWorktree(repo, wt); err != nil || ok {
		t.Errorf("IsRegisteredWorktree after remove = %v, %v, want false, nil", ok, err)
	}
}

func TestRemoveWorktreeDirtyRefusedWithoutForce(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(repo, ".worktrees", "feature")
	if err := AddWorktree(repo, wt, "feature", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}
	// Make the worktree dirty (modify a tracked file).
	if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RemoveWorktree(repo, wt, false); err == nil {
		t.Fatal("RemoveWorktree() error = nil, want git to refuse a dirty worktree without force")
	}
	// The dir must still be present (git refused).
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("worktree dir should remain after a refused remove: %v", err)
	}

	// With force the same removal succeeds.
	if err := RemoveWorktree(repo, wt, true); err != nil {
		t.Fatalf("RemoveWorktree(force) error = %v", err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree dir still present after forced remove: err=%v", err)
	}
}

func TestDeleteBranchMergedAndUnmerged(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	// A branch pointing at HEAD is "merged" into main, so -d deletes it.
	testutil.RunGit(t, repo, "branch", "merged-branch")
	if err := DeleteBranch(repo, "merged-branch", false); err != nil {
		t.Fatalf("DeleteBranch(merged, -d) error = %v, want it to delete a merged branch", err)
	}
	if ok, _ := BranchExists(repo, "merged-branch"); ok {
		t.Error("merged-branch still exists after DeleteBranch")
	}

	// A branch with a commit not on main is unmerged, so -d must refuse.
	testutil.RunGit(t, repo, "checkout", "-b", "unmerged-branch")
	if err := os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, repo, "add", "extra.txt")
	testutil.RunGit(t, repo, "commit", "-q", "-m", "extra")
	testutil.RunGit(t, repo, "checkout", "main")

	if err := DeleteBranch(repo, "unmerged-branch", false); err == nil {
		t.Fatal("DeleteBranch(unmerged, -d) error = nil, want git to refuse an unmerged branch")
	}
	if ok, _ := BranchExists(repo, "unmerged-branch"); !ok {
		t.Error("unmerged-branch should survive a refused -d delete")
	}

	// -D force-deletes it regardless of merge state.
	if err := DeleteBranch(repo, "unmerged-branch", true); err != nil {
		t.Fatalf("DeleteBranch(unmerged, -D) error = %v", err)
	}
	if ok, _ := BranchExists(repo, "unmerged-branch"); ok {
		t.Error("unmerged-branch still exists after forced -D delete")
	}
}

func TestWorktreeBranchReturnsActualBranch(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(repo, ".worktrees", "feature")
	if err := AddWorktree(repo, wt, "sifatul/feature", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}

	got, err := WorktreeBranch(repo, wt)
	if err != nil {
		t.Fatalf("WorktreeBranch() error = %v", err)
	}
	if got != "sifatul/feature" {
		t.Errorf("WorktreeBranch() = %q, want sifatul/feature", got)
	}

	// After a rename the reported branch follows the actual HEAD, not the old
	// name -- this is what lets --rm delete the real branch.
	testutil.RunGit(t, wt, "branch", "-m", "sifatul/renamed")
	got, err = WorktreeBranch(repo, wt)
	if err != nil {
		t.Fatalf("WorktreeBranch() after rename error = %v", err)
	}
	if got != "sifatul/renamed" {
		t.Errorf("WorktreeBranch() after rename = %q, want sifatul/renamed", got)
	}

	// An unregistered path yields "" (no error).
	got, err = WorktreeBranch(repo, filepath.Join(dir, "nope"))
	if err != nil {
		t.Fatalf("WorktreeBranch(unregistered) error = %v", err)
	}
	if got != "" {
		t.Errorf("WorktreeBranch(unregistered) = %q, want empty", got)
	}
}

// ---------------------------------------------------------------------------
// GitCommonDir / EnsureExcluded
// ---------------------------------------------------------------------------

func TestGitCommonDirAtRoot(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	got, err := GitCommonDir(repo)
	if err != nil {
		t.Fatalf("GitCommonDir() error = %v", err)
	}
	if canon(t, got) != canon(t, filepath.Join(repo, ".git")) {
		t.Errorf("GitCommonDir() = %q, want %q", got, filepath.Join(repo, ".git"))
	}
}

// TestGitCommonDirFromWorktree exercises the case the ignore-handling logic
// exists for: inside a worktree checkout, .git is a file (a gitdir pointer),
// not a directory, so <root>/.git/info/exclude would be wrong. GitCommonDir
// must resolve to the *main* repository's .git directory instead.
func TestGitCommonDirFromWorktree(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(repo, ".worktrees", "feature")
	if err := AddWorktree(repo, wt, "feature", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}

	// The worktree's own .git is a file, not a directory.
	info, err := os.Lstat(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatalf("Lstat(worktree .git): %v", err)
	}
	if info.IsDir() {
		t.Fatal("worktree .git is a directory, want a file (gitdir pointer) for this test to be meaningful")
	}

	got, err := GitCommonDir(wt)
	if err != nil {
		t.Fatalf("GitCommonDir(worktree) error = %v", err)
	}
	if canon(t, got) != canon(t, filepath.Join(repo, ".git")) {
		t.Errorf("GitCommonDir(worktree) = %q, want the main repo's %q", got, filepath.Join(repo, ".git"))
	}
}

func TestEnsureExcludedCreatesFileWhenAbsent(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	if err := os.Remove(excludePath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	if err := EnsureExcluded(repo, ".worktrees/"); err != nil {
		t.Fatalf("EnsureExcluded() error = %v", err)
	}

	b, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading exclude file: %v", err)
	}
	if got := string(b); got != ".worktrees/\n" {
		t.Errorf("exclude file content = %q, want %q", got, ".worktrees/\n")
	}
}

func TestEnsureExcludedAppendsWhenMissing(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	if err := os.WriteFile(excludePath, []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := EnsureExcluded(repo, ".worktrees/"); err != nil {
		t.Fatalf("EnsureExcluded() error = %v", err)
	}

	b, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != "*.log\n.worktrees/\n" {
		t.Errorf("exclude file content = %q, want %q", got, "*.log\n.worktrees/\n")
	}
}

func TestEnsureExcludedAppendsWithoutTrailingNewlineInFile(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	// No trailing newline on the last existing line.
	if err := os.WriteFile(excludePath, []byte("*.log"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := EnsureExcluded(repo, ".worktrees/"); err != nil {
		t.Fatalf("EnsureExcluded() error = %v", err)
	}

	b, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != "*.log\n.worktrees/\n" {
		t.Errorf("exclude file content = %q, want %q", got, "*.log\n.worktrees/\n")
	}
}

func TestEnsureExcludedNotDuplicatedWhenPresent(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	if err := EnsureExcluded(repo, ".worktrees/"); err != nil {
		t.Fatalf("first EnsureExcluded() error = %v", err)
	}
	if err := EnsureExcluded(repo, ".worktrees/"); err != nil {
		t.Fatalf("second EnsureExcluded() error = %v", err)
	}

	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	b, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	count := strings.Count(string(b), ".worktrees/")
	if count != 1 {
		t.Errorf(".worktrees/ appears %d times in exclude file, want exactly 1:\n%s", count, string(b))
	}
}

func TestEnsureExcludedFromWorktreeWritesToMainRepo(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)
	wt := filepath.Join(repo, ".worktrees", "feature")
	if err := AddWorktree(repo, wt, "feature", true); err != nil {
		t.Fatalf("AddWorktree() error = %v", err)
	}

	if err := EnsureExcluded(wt, ".worktrees/"); err != nil {
		t.Fatalf("EnsureExcluded(worktree) error = %v", err)
	}

	b, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("main repo exclude file not written: %v", err)
	}
	if !strings.Contains(string(b), ".worktrees/") {
		t.Errorf("main repo exclude file = %q, want it to contain %q", string(b), ".worktrees/")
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

// ---------------------------------------------------------------------------
// ListManagedWorktrees
// ---------------------------------------------------------------------------

func TestListManagedWorktreesEmpty(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	items, err := ListManagedWorktrees(repo)
	if err != nil {
		t.Fatalf("ListManagedWorktrees() error = %v", err)
	}
	if len(items) != 0 {
		t.Errorf("ListManagedWorktrees() = %v, want empty", items)
	}
}

// TestListManagedWorktreesFiltersToDotWorktreesDir is the core porcelain
// parsing test: it registers two worktrees under <root>/.worktrees/ (which
// must be returned, with the refs/heads/ prefix stripped from the branch)
// and one registered via raw git OUTSIDE .worktrees/ (a sibling directory),
// which must be excluded even though it is a perfectly valid git worktree.
func TestListManagedWorktreesFiltersToDotWorktreesDir(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	wt1 := filepath.Join(repo, ".worktrees", "fix-auth")
	if err := AddWorktree(repo, wt1, "sifatul/fix-auth", true); err != nil {
		t.Fatalf("AddWorktree(fix-auth) error = %v", err)
	}
	wt2 := filepath.Join(repo, ".worktrees", "add-tests")
	if err := AddWorktree(repo, wt2, "sifatul/add-tests", true); err != nil {
		t.Fatalf("AddWorktree(add-tests) error = %v", err)
	}
	outside := filepath.Join(dir, "repo.outside-worktree")
	if err := AddWorktree(repo, outside, "outside-branch", true); err != nil {
		t.Fatalf("AddWorktree(outside) error = %v", err)
	}

	items, err := ListManagedWorktrees(repo)
	if err != nil {
		t.Fatalf("ListManagedWorktrees() error = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ListManagedWorktrees() = %+v, want exactly 2 entries", items)
	}

	byTitle := map[string]WorktreeInfo{}
	for _, it := range items {
		byTitle[it.Title] = it
	}

	got1, ok := byTitle["fix-auth"]
	if !ok {
		t.Fatalf("ListManagedWorktrees() = %+v, want an entry titled %q", items, "fix-auth")
	}
	if got1.Branch != "sifatul/fix-auth" {
		t.Errorf("fix-auth branch = %q, want %q (refs/heads/ stripped)", got1.Branch, "sifatul/fix-auth")
	}
	if canon(t, got1.Path) != canon(t, wt1) {
		t.Errorf("fix-auth path = %q, want %q", got1.Path, wt1)
	}

	got2, ok := byTitle["add-tests"]
	if !ok {
		t.Fatalf("ListManagedWorktrees() = %+v, want an entry titled %q", items, "add-tests")
	}
	if got2.Branch != "sifatul/add-tests" {
		t.Errorf("add-tests branch = %q, want %q (refs/heads/ stripped)", got2.Branch, "sifatul/add-tests")
	}
	if canon(t, got2.Path) != canon(t, wt2) {
		t.Errorf("add-tests path = %q, want %q", got2.Path, wt2)
	}

	for _, it := range items {
		if it.Title == "outside-branch" || canon(t, it.Path) == canon(t, outside) {
			t.Errorf("ListManagedWorktrees() = %+v, must not include the worktree registered outside .worktrees/", items)
		}
	}
}

// TestListManagedWorktreesExcludesDetachedHead verifies a worktree in a
// detached-HEAD state -- whose porcelain block has no "branch" line -- is
// excluded even when it lives under .worktrees/. grove only ever creates
// worktrees on a branch, so a detached entry cannot be one of grove's.
func TestListManagedWorktreesExcludesDetachedHead(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	onBranch := filepath.Join(repo, ".worktrees", "on-branch")
	if err := AddWorktree(repo, onBranch, "on-branch", true); err != nil {
		t.Fatalf("AddWorktree(on-branch) error = %v", err)
	}
	// A detached-HEAD worktree, also under .worktrees/, registered via raw git.
	detached := filepath.Join(repo, ".worktrees", "detached")
	testutil.RunGit(t, repo, "worktree", "add", "--detach", detached, "HEAD")

	items, err := ListManagedWorktrees(repo)
	if err != nil {
		t.Fatalf("ListManagedWorktrees() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("ListManagedWorktrees() = %+v, want exactly 1 (the detached worktree must be excluded)", items)
	}
	if items[0].Title != "on-branch" {
		t.Errorf("listed entry = %q, want only the on-branch worktree", items[0].Title)
	}
}

// TestListManagedWorktreesRespectsPathBoundary verifies the trailing-separator
// boundary in the .worktrees/ prefix match: a sibling directory named
// .worktrees-backup shares the ".worktrees" textual prefix but is not under
// .worktrees/, so it must not be listed.
func TestListManagedWorktreesRespectsPathBoundary(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	real := filepath.Join(repo, ".worktrees", "real")
	if err := AddWorktree(repo, real, "real", true); err != nil {
		t.Fatalf("AddWorktree(real) error = %v", err)
	}
	// Sibling of .worktrees/, directly under the repo root, sharing the textual
	// prefix ".worktrees".
	backup := filepath.Join(repo, ".worktrees-backup")
	if err := AddWorktree(repo, backup, "backup-branch", true); err != nil {
		t.Fatalf("AddWorktree(.worktrees-backup) error = %v", err)
	}

	items, err := ListManagedWorktrees(repo)
	if err != nil {
		t.Fatalf("ListManagedWorktrees() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("ListManagedWorktrees() = %+v, want exactly 1 (.worktrees-backup must be excluded)", items)
	}
	if items[0].Title != "real" {
		t.Errorf("listed entry = %q, want only the worktree under .worktrees/", items[0].Title)
	}
	for _, it := range items {
		if canon(t, it.Path) == canon(t, backup) {
			t.Errorf("ListManagedWorktrees() = %+v, must not include the .worktrees-backup sibling", items)
		}
	}
}

// TestListManagedWorktreesStripsRepoPrefix proves the title-derivation for both
// naming schemes: a new-style dir "<repo>-<title>" reports the title with the
// "<repo>-" prefix stripped, while an old-style un-prefixed dir (created before
// the prefix scheme) falls back to reporting its full basename unchanged.
func TestListManagedWorktreesStripsRepoPrefix(t *testing.T) {
	testutil.RequireGit(t)
	dir := testutil.ItestDir(t)
	repo := filepath.Join(dir, "repo")
	testutil.InitGitRepo(t, repo)

	// New scheme: dir basename is "<repo>-<title>", so the title is stripped.
	prefixed := filepath.Join(repo, ".worktrees", "repo-prefixed")
	if err := AddWorktree(repo, prefixed, "sifatul/prefixed", true); err != nil {
		t.Fatalf("AddWorktree(repo-prefixed) error = %v", err)
	}
	// Old scheme: dir basename does not start with "<repo>-", so the full
	// basename is used as the title unchanged (the un-prefixed fallback).
	legacy := filepath.Join(repo, ".worktrees", "legacy-thing")
	if err := AddWorktree(repo, legacy, "sifatul/legacy-thing", true); err != nil {
		t.Fatalf("AddWorktree(legacy-thing) error = %v", err)
	}

	items, err := ListManagedWorktrees(repo)
	if err != nil {
		t.Fatalf("ListManagedWorktrees() error = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ListManagedWorktrees() = %+v, want exactly 2 entries", items)
	}

	byTitle := map[string]WorktreeInfo{}
	for _, it := range items {
		byTitle[it.Title] = it
	}

	got1, ok := byTitle["prefixed"]
	if !ok {
		t.Fatalf("ListManagedWorktrees() = %+v, want an entry titled %q (with the repo prefix stripped)", items, "prefixed")
	}
	if got1.Branch != "sifatul/prefixed" {
		t.Errorf("prefixed branch = %q, want %q (refs/heads/ stripped)", got1.Branch, "sifatul/prefixed")
	}
	if canon(t, got1.Path) != canon(t, prefixed) {
		t.Errorf("prefixed path = %q, want %q", got1.Path, prefixed)
	}

	got2, ok := byTitle["legacy-thing"]
	if !ok {
		t.Fatalf("ListManagedWorktrees() = %+v, want an entry titled %q (un-prefixed fallback)", items, "legacy-thing")
	}
	if got2.Branch != "sifatul/legacy-thing" {
		t.Errorf("legacy-thing branch = %q, want %q (refs/heads/ stripped)", got2.Branch, "sifatul/legacy-thing")
	}
	if canon(t, got2.Path) != canon(t, legacy) {
		t.Errorf("legacy-thing path = %q, want %q", got2.Path, legacy)
	}
}
