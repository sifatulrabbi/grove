package workflow

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/testutil"
)

func branchRemoteFixture(t *testing.T) (repo, remote, upstream string) {
	t.Helper()
	testutil.RequireGit(t)
	dir := t.TempDir()
	upstream = filepath.Join(dir, "upstream")
	testutil.InitGitRepo(t, upstream)
	testutil.RunGit(t, upstream, "checkout", "-q", "-b", "nahiyan/review")
	if err := os.WriteFile(filepath.Join(upstream, "review.txt"), []byte("from teammate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, upstream, "add", "review.txt")
	testutil.RunGit(t, upstream, "commit", "-q", "-m", "teammate review")
	testutil.RunGit(t, upstream, "checkout", "-q", "main")

	remote = filepath.Join(dir, "remote.git")
	testutil.RunGit(t, dir, "clone", "-q", "--bare", upstream, remote)
	repo = filepath.Join(dir, "repo")
	testutil.RunGit(t, dir, "clone", "-q", remote, repo)
	testutil.RunGit(t, repo, "config", "user.email", "grove@example.com")
	testutil.RunGit(t, repo, "config", "user.name", "Grove Test")
	return repo, remote, upstream
}

func TestExplicitBranchFetchesAndAdoptsUpstream(t *testing.T) {
	repo, remote, upstream := branchRemoteFixture(t)
	testutil.RunGit(t, upstream, "checkout", "-q", "nahiyan/review")
	if err := os.WriteFile(filepath.Join(upstream, "fetched.txt"), []byte("latest upstream\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, upstream, "add", "fetched.txt")
	testutil.RunGit(t, upstream, "commit", "-q", "-m", "latest upstream")
	testutil.RunGit(t, upstream, "push", "-q", remote, "nahiyan/review")
	t.Chdir(repo)
	engine := NewEngine(io.Discard)
	settings := WorktreeSettings{BranchPrefix: "task/", SessionPrefix: "test-proj-"}
	beforePlanRef := testutil.RunGit(t, repo, "rev-parse", "origin/nahiyan/review")
	plan, err := engine.PlanWorktree(settings, CreateWorktreeOptions{Title: "review", Branch: "nahiyan/review", GuardCollisions: true})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.WouldFetch || plan.Commit == beforePlanRef {
		t.Fatalf("plan = %+v, want newer upstream commit without local ref update", plan)
	}
	if afterPlanRef := testutil.RunGit(t, repo, "rev-parse", "origin/nahiyan/review"); afterPlanRef != beforePlanRef {
		t.Fatalf("dry-run changed remote-tracking ref from %s to %s", beforePlanRef, afterPlanRef)
	}

	result, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "review", Branch: "nahiyan/review", GuardCollisions: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Branch != "nahiyan/review" || result.Disposition != BranchAdopted || !result.Fetched || result.SourceRef != "origin/nahiyan/review" {
		t.Fatalf("result = %+v, want fetched adopted upstream branch", result)
	}
	if result.Commit == "" {
		t.Fatal("result commit is empty")
	}
	if b, err := os.ReadFile(filepath.Join(result.Path, "review.txt")); err != nil || string(b) != "from teammate\n" {
		t.Fatalf("review file = %q, err = %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(result.Path, "fetched.txt")); err != nil || string(b) != "latest upstream\n" {
		t.Fatalf("fetched file = %q, err = %v", b, err)
	}
	if got := strings.TrimSpace(testutil.RunGit(t, repo, "config", "--get", "branch.nahiyan/review.remote")); got != "origin" {
		t.Fatalf("tracking remote = %q, want origin", got)
	}
	removed, err := engine.RemoveWorktree(settings, RemoveWorktreeOptions{Title: "review", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if removed.BranchDeleted || removed.BranchDisposition != BranchAdopted {
		t.Fatalf("remove result = %+v, want adopted branch kept", removed)
	}
}

func TestExplicitBranchMissingFailsBeforeWorkspaceMutation(t *testing.T) {
	repo, _, _ := branchRemoteFixture(t)
	t.Chdir(repo)
	engine := NewEngine(io.Discard)
	settings := WorktreeSettings{BranchPrefix: "task/"}

	_, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "missing", Branch: "nahiyan/missing", GuardCollisions: true})
	var actionable *ActionableError
	if !errors.As(err, &actionable) || actionable.Code != "branch_not_found" {
		t.Fatalf("error = %v, want branch_not_found actionable error", err)
	}
	if _, statErr := os.Stat(filepath.Join(repo, ".worktrees", "repo-missing")); !os.IsNotExist(statErr) {
		t.Fatalf("missing worktree stat error = %v, want not exist", statErr)
	}
	if exists, err := gitx.BranchExists(repo, "nahiyan/missing"); err != nil || exists {
		t.Fatalf("missing branch exists = %v, err = %v", exists, err)
	}
}

func TestConventionalWorkFailsOnLeafCollisionUnlessForced(t *testing.T) {
	repo, _, _ := branchRemoteFixture(t)
	t.Chdir(repo)
	engine := NewEngine(io.Discard)
	settings := WorktreeSettings{BranchPrefix: "task/"}

	_, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "review", GuardCollisions: true})
	var actionable *ActionableError
	if !errors.As(err, &actionable) || actionable.Code != "branch_leaf_collision" {
		t.Fatalf("error = %v, want branch_leaf_collision", err)
	}
	if !strings.Contains(strings.Join(actionable.Candidates, " "), "origin/nahiyan/review") {
		t.Fatalf("candidates = %v, want remote teammate branch", actionable.Candidates)
	}
	forced, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "review", GuardCollisions: true, ForceNewBranch: true})
	if err != nil {
		t.Fatal(err)
	}
	if forced.Branch != "task/review" || forced.Disposition != BranchCreated {
		t.Fatalf("forced result = %+v, want new conventional branch", forced)
	}
}

func TestExplicitBranchFastForwardsBehindLocalAndRejectsDivergence(t *testing.T) {
	repo, _, _ := branchRemoteFixture(t)
	t.Chdir(repo)
	engine := NewEngine(io.Discard)
	settings := WorktreeSettings{BranchPrefix: "task/"}

	testutil.RunGit(t, repo, "branch", "nahiyan/review", "main")
	fastForwarded, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "fast-forward", Branch: "nahiyan/review"})
	if err != nil {
		t.Fatal(err)
	}
	if !fastForwarded.FastForwarded {
		t.Fatalf("result = %+v, want local branch fast-forwarded", fastForwarded)
	}
	if got, want := testutil.RunGit(t, repo, "rev-parse", "nahiyan/review"), testutil.RunGit(t, repo, "rev-parse", "origin/nahiyan/review"); got != want {
		t.Fatalf("local oid = %s, upstream oid = %s", got, want)
	}
	if _, err := engine.RemoveWorktree(settings, RemoveWorktreeOptions{Title: "fast-forward", Force: true}); err != nil {
		t.Fatal(err)
	}

	testutil.RunGit(t, repo, "branch", "-f", "nahiyan/review", "main")
	testutil.RunGit(t, repo, "checkout", "-q", "nahiyan/review")
	if err := os.WriteFile(filepath.Join(repo, "local.txt"), []byte("local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, repo, "add", "local.txt")
	testutil.RunGit(t, repo, "commit", "-q", "-m", "local divergence")
	testutil.RunGit(t, repo, "checkout", "-q", "main")
	_, err = engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "diverged", Branch: "nahiyan/review"})
	var actionable *ActionableError
	if !errors.As(err, &actionable) || actionable.Code != "branch_not_fast_forward" {
		t.Fatalf("error = %v, want branch_not_fast_forward", err)
	}
}
