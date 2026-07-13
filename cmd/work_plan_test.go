package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

func TestWorkDryRunReportsEffectsWithoutMutation(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)
	if err := os.WriteFile(filepath.Join(repo, ".env.local"), []byte("SECRET=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	beforeWorktrees := testutil.RunGit(t, repo, "worktree", "list", "--porcelain")
	beforeRefs := testutil.RunGit(t, repo, "for-each-ref", "--format=%(refname) %(objectname)")
	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	beforeExclude, _ := os.ReadFile(excludePath)

	stdout, stderr, err := runCLI(t, []string{"work", "on", "preview", "to", "inspect first", "--dry-run", "--json"})
	if err != nil {
		t.Fatalf("work --dry-run error = %v (stderr=%s)", err, stderr)
	}
	plan := decodeJSONObject(t, stdout)
	if plan["action"] != "create" || plan["branch"] != "sifatul/preview" || plan["branch_disposition"] != "created" {
		t.Fatalf("plan = %v", plan)
	}
	copyFiles := plan["copy_files"].([]any)
	if len(copyFiles) != 1 || copyFiles[0] != ".env.local" {
		t.Fatalf("copy files = %v, want .env.local", copyFiles)
	}
	if plan["handoff_would_be_seeded"] != true || plan["session"] != "proj-repo-preview" {
		t.Fatalf("plan = %v, want handoff and session", plan)
	}
	if _, statErr := os.Stat(filepath.Join(repo, ".worktrees", "repo-preview")); !os.IsNotExist(statErr) {
		t.Fatalf("worktree stat = %v, want absent", statErr)
	}
	if exists, err := branchExists(t, repo, "sifatul/preview"); err != nil || exists {
		t.Fatalf("branch exists = %v, err = %v", exists, err)
	}
	if after := testutil.RunGit(t, repo, "worktree", "list", "--porcelain"); after != beforeWorktrees {
		t.Fatalf("worktree registrations changed\nbefore=%s\nafter=%s", beforeWorktrees, after)
	}
	if after := testutil.RunGit(t, repo, "for-each-ref", "--format=%(refname) %(objectname)"); after != beforeRefs {
		t.Fatalf("refs changed\nbefore=%s\nafter=%s", beforeRefs, after)
	}
	if len(ft.Lines(t)) != 0 {
		t.Fatalf("dry-run contacted tmux: %v", ft.Lines(t))
	}
	afterExclude, _ := os.ReadFile(excludePath)
	if string(afterExclude) != string(beforeExclude) {
		t.Fatalf("dry-run changed local exclude\nbefore=%q\nafter=%q", beforeExclude, afterExclude)
	}
}
