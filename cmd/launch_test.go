package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

func TestLaunchExplicitAgentInExistingProject(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	fake := testutil.NewFakeTmux(t)
	t.Chdir(root)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"codex", "on", "api", "to", "fix the user's $PATH"})
	stdout, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}
	if strings.TrimSpace(stdout) != "proj-api:agent-codex" {
		t.Fatalf("stdout = %q", stdout)
	}
	calls := strings.Join(fake.Lines(t), "\n")
	for _, want := range []string{
		"new-session -d -s proj-api",
		"new-window -t =proj-api -n agent-codex",
		"send-keys -t =proj-api:=agent-codex -l",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("tmux calls missing %q:\n%s", want, calls)
		}
	}
	if !strings.Contains(calls, `'fix the user'\''s $PATH'`) {
		t.Errorf("message not safely quoted:\n%s", calls)
	}
}

func TestLaunchInfersCurrentWorktree(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	worktree := filepath.Join(root, ".worktrees", "api-fix-auth")
	if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, root, "worktree", "add", "-q", "-b", "sifatul/fix-auth", worktree)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	testutil.NewFakeTmux(t)
	t.Chdir(worktree)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"claude-fable", "to", "review this"})
	stdout, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}
	if strings.TrimSpace(stdout) != "proj-api-fix-auth:agent-claude-fable" {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestLaunchRequiresMessage(t *testing.T) {
	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"codex", "on", "api"})
	_, _, err := captureCommandIO(t, cmd.Execute)
	if err == nil || !strings.Contains(err.Error(), `"to" MESSAGE is required`) {
		t.Fatalf("error = %v", err)
	}
}
