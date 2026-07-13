package workflow

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

func TestCreateWorktreePreparesSessionWithoutLaunchingAnything(t *testing.T) {
	testutil.RequireGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	ft := testutil.NewFakeTmux(t)

	result, err := NewEngine(io.Discard).CreateWorktree(WorktreeSettings{
		BranchPrefix: "task/", SessionPrefix: "proj-",
		CreateDirs: []string{".planning"}, TmuxWindows: []string{"shell", "agent"},
	}, CreateWorktreeOptions{Title: "fix-auth", UseTmux: true, GoalGiven: true, Goal: "fix redirect"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Session == nil || !result.SessionCreated || !result.HandoffSeeded {
		t.Fatalf("result = %+v, want prepared session and handoff", result)
	}
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "send-keys ") {
			t.Fatalf("unexpected launch/input command during worktree preparation: %q", line)
		}
	}
}
