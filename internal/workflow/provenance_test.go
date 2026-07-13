package workflow

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/testutil"
)

func provenanceSettings() WorktreeSettings {
	return WorktreeSettings{BranchPrefix: "task/", SessionPrefix: "test-proj-"}
}

func TestFinishDeletesOnlyBranchCreatedByGrove(t *testing.T) {
	testutil.RequireGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	testutil.NewFakeTmux(t)
	engine := NewEngine(io.Discard)

	created, err := engine.CreateWorktree(provenanceSettings(), CreateWorktreeOptions{Title: "created"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Disposition != BranchCreated {
		t.Fatalf("disposition = %q, want %q", created.Disposition, BranchCreated)
	}
	removed, err := engine.RemoveWorktree(provenanceSettings(), RemoveWorktreeOptions{Title: "created"})
	if err != nil {
		t.Fatal(err)
	}
	if !removed.BranchDeleted || removed.BranchDisposition != BranchCreated {
		t.Fatalf("remove result = %+v, want created branch deleted", removed)
	}
	if exists, err := gitx.BranchExists(repo, "task/created"); err != nil || exists {
		t.Fatalf("created branch exists = %v, err = %v; want deleted", exists, err)
	}

	testutil.RunGit(t, repo, "branch", "task/adopted")
	adopted, err := engine.CreateWorktree(provenanceSettings(), CreateWorktreeOptions{Title: "adopted"})
	if err != nil {
		t.Fatal(err)
	}
	if adopted.Disposition != BranchAdopted {
		t.Fatalf("disposition = %q, want %q", adopted.Disposition, BranchAdopted)
	}
	removed, err = engine.RemoveWorktree(provenanceSettings(), RemoveWorktreeOptions{Title: "adopted", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if removed.BranchDeleted || removed.BranchDisposition != BranchAdopted {
		t.Fatalf("remove result = %+v, want adopted branch kept", removed)
	}
	if exists, err := gitx.BranchExists(repo, "task/adopted"); err != nil || !exists {
		t.Fatalf("adopted branch exists = %v, err = %v; want kept", exists, err)
	}
}

func TestFinishKeepsUnknownRebranchedAndDetachedBranches(t *testing.T) {
	testutil.RequireGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	testutil.NewFakeTmux(t)
	engine := NewEngine(io.Discard)
	settings := provenanceSettings()

	unknownPath := filepath.Join(repo, ".worktrees", "repo-unknown")
	testutil.RunGit(t, repo, "worktree", "add", "-q", "-b", "task/unknown", unknownPath)
	unknown, err := engine.RemoveWorktree(settings, RemoveWorktreeOptions{Title: "unknown", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if unknown.BranchDeleted || unknown.BranchDisposition != BranchUnknown {
		t.Fatalf("unknown remove result = %+v, want branch kept", unknown)
	}

	rebranched, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "rebranched"})
	if err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, rebranched.Path, "branch", "-m", "other/rebranched")
	rebranchedRemoved, err := engine.RemoveWorktree(settings, RemoveWorktreeOptions{Title: "rebranched", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if rebranchedRemoved.BranchDeleted {
		t.Fatalf("rebranched remove result = %+v, want branch kept", rebranchedRemoved)
	}

	detached, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "detached"})
	if err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, detached.Path, "checkout", "--detach", "-q")
	detachedRemoved, err := engine.RemoveWorktree(settings, RemoveWorktreeOptions{Title: "detached", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if detachedRemoved.BranchDeleted || detachedRemoved.Branch != "" {
		t.Fatalf("detached remove result = %+v, want no branch deletion", detachedRemoved)
	}
	for _, branch := range []string{"task/unknown", "other/rebranched", "task/detached"} {
		if exists, err := gitx.BranchExists(repo, branch); err != nil || !exists {
			t.Errorf("branch %s exists = %v, err = %v; want kept", branch, exists, err)
		}
	}
}

func TestCorruptProvenanceFailsSafe(t *testing.T) {
	testutil.RequireGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	testutil.NewFakeTmux(t)
	engine := NewEngine(io.Discard)
	settings := provenanceSettings()

	prepared, err := engine.CreateWorktree(settings, CreateWorktreeOptions{Title: "corrupt"})
	if err != nil {
		t.Fatal(err)
	}
	path, err := provenanceFile(repo, prepared.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err := engine.RemoveWorktree(settings, RemoveWorktreeOptions{Title: "corrupt", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if removed.BranchDeleted || removed.BranchDisposition != BranchUnknown {
		t.Fatalf("remove result = %+v, want corrupt provenance to keep branch", removed)
	}
}
