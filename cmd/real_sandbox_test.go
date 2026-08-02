package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// TestRealSandboxWorktreeAndTmuxLifecycle executes the real compiled Grove
// binary against real Git, real worktrees, the real filesystem, and a real
// tmux server selected by a unique socket. It is opt-in because it creates
// real tmux processes and is intentionally slower than the normal suite.
func TestRealSandboxWorktreeAndTmuxLifecycle(t *testing.T) {
	if os.Getenv("GROVE_REAL_SANDBOX") != "1" {
		t.Skip("set GROVE_REAL_SANDBOX=1 to run real Git/worktree/tmux integration")
	}

	bin := e2eBinary(t)
	sandbox := testutil.NewRealSandbox(t)
	sandbox.RequireTmux(t)
	sandbox.WriteConfig(t, fmt.Sprintf(`
default_profile = "personal"

[profiles.personal]
root = %s
branch_prefix = "sandbox/"
session_prefix = "grove-sandbox-"
copy_patterns = [".env"]
create_dirs = [".planning"]
tmux_windows = ["shell"]
`, strconv.Quote(sandbox.Projects)))

	stdout, stderr, err := sandbox.Run(t, bin, "new", "api", "at", "personal")
	if err != nil {
		t.Fatalf("real grove new: %v\nstdout=%s\nstderr=%s\n%s", err, stdout, stderr, sandbox)
	}
	project := filepath.Join(sandbox.Projects, "api")
	if got := strings.TrimSpace(stdout); got != project {
		t.Fatalf("grove new path = %q, want %q", got, project)
	}
	project = realPath(t, project)
	sandbox.RequireInside(t, project)

	// The v2 new command intentionally leaves an unborn repository. Seed a
	// real local commit so the real git worktree add operation has a base.
	sandbox.Git(t, project, "config", "user.email", "grove-real-sandbox@example.com")
	sandbox.Git(t, project, "config", "user.name", "grove real sandbox")
	sandbox.Git(t, project, "add", "README.md")
	sandbox.Git(t, project, "commit", "-q", "-m", "sandbox base commit")

	stdout, stderr, err = sandbox.RunIn(t, project, bin, "work", "on", "fix-auth", "--json")
	if err != nil {
		t.Fatalf("real grove work: %v\nstdout=%s\nstderr=%s\n%s", err, stdout, stderr, sandbox)
	}
	var prepared workResult
	if err := json.Unmarshal([]byte(stdout), &prepared); err != nil {
		t.Fatalf("real grove work JSON = %q: %v", stdout, err)
	}
	worktree := filepath.Join(project, ".worktrees", "api-fix-auth")
	worktree = realPath(t, worktree)
	if prepared.Path != worktree || !prepared.Created || prepared.Branch != "sandbox/fix-auth" {
		t.Fatalf("real grove work result = %+v, want created sandbox/fix-auth at %s", prepared, worktree)
	}
	sandbox.RequireInside(t, worktree)
	if _, err := os.Stat(worktree); err != nil {
		t.Fatalf("real worktree missing: %v", err)
	}

	worktreeList := sandbox.Git(t, project, "worktree", "list", "--porcelain")
	if !strings.Contains(worktreeList, "worktree "+worktree) || !strings.Contains(worktreeList, "branch refs/heads/sandbox/fix-auth") {
		t.Fatalf("real git worktree list = %q", worktreeList)
	}
	session := "grove-sandbox-api-fix-auth"
	windows := sandbox.Tmux(t, "list-windows", "-t", "="+session, "-F", "#{window_name}")
	if strings.TrimSpace(windows) != "shell" {
		t.Fatalf("real tmux windows = %q, want shell", windows)
	}

	marker := filepath.Join(sandbox.Root, "launch-marker")
	launchCommand := fmt.Sprintf("printf 'real-launch\\n' > %s", marker)
	stdout, stderr, err = sandbox.RunIn(t, worktree, bin, "launch", "sandbox", "with", launchCommand, "on", "fix-auth", "--json")
	if err != nil {
		t.Fatalf("real grove launch: %v\nstdout=%s\nstderr=%s\n%s", err, stdout, stderr, sandbox)
	}
	var launched struct {
		Agent, Session, Window string
		Submitted              bool
	}
	if err := json.Unmarshal([]byte(stdout), &launched); err != nil {
		t.Fatalf("real grove launch JSON = %q: %v", stdout, err)
	}
	if launched.Agent != "sandbox" || launched.Session != session || launched.Window != "agent-sandbox" || !launched.Submitted {
		t.Fatalf("real grove launch result = %+v", launched)
	}
	waitForFile(t, marker)
	if got, err := os.ReadFile(marker); err != nil || string(got) != "real-launch\n" {
		t.Fatalf("real launch marker = %q, %v", got, err)
	}

	stdout, stderr, err = sandbox.RunIn(t, project, bin, "finish", "fix-auth", "--json")
	if err != nil {
		t.Fatalf("real grove finish: %v\nstdout=%s\nstderr=%s\n%s", err, stdout, stderr, sandbox)
	}
	var finished struct {
		Path          string `json:"path"`
		Removed       bool   `json:"removed"`
		SessionKilled bool   `json:"session_killed"`
		BranchDeleted bool   `json:"branch_deleted"`
	}
	if err := json.Unmarshal([]byte(stdout), &finished); err != nil {
		t.Fatalf("real grove finish JSON = %q: %v", stdout, err)
	}
	if finished.Path != worktree || !finished.Removed || !finished.SessionKilled || !finished.BranchDeleted {
		t.Fatalf("real grove finish result = %+v", finished)
	}
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Fatalf("real worktree still exists after finish: err=%v", err)
	}
	if got := strings.TrimSpace(sandbox.Git(t, project, "branch", "--list", "sandbox/fix-auth")); got != "" {
		t.Fatalf("real branch still exists after finish: %q", got)
	}
	if got := strings.TrimSpace(sandbox.Tmux(t, "list-sessions", "-F", "#{session_name}")); strings.Contains(got, session) {
		t.Fatalf("real task tmux session still exists: %q", got)
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for real command marker %s", path)
}

func realPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve real path %s: %v", path, err)
	}
	return resolved
}
