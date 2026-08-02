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
	"github.com/sifatulrabbi/grove/internal/tmuxx"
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
	testutil.InstallInterruptCleanup(t, sandbox.Cleanup)
	sandbox.WriteConfig(t, fmt.Sprintf(`
default_profile = "personal"

[profiles.personal]
root = %s
branch_prefix = "sandbox/"
session_prefix = "grove-sandbox-"
copy_patterns = [".env"]
create_dirs = [".planning"]
tmux_windows = ["shell"]
`, strconv.Quote(sandbox.Projects())))

	stdout, stderr, err := sandbox.Run(t, bin, "new", "api", "at", "personal")
	if err != nil {
		t.Fatalf("real grove new: %v\nstdout=%s\nstderr=%s\n%s", err, stdout, stderr, sandbox)
	}
	project := filepath.Join(sandbox.Projects(), "api")
	if got := strings.TrimSpace(stdout); got != project {
		t.Fatalf("grove new path = %q, want %q", got, project)
	}
	project = realPath(t, project)
	sandbox.RequireInside(t, project)
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("SANDBOX=1\n"), 0o600); err != nil {
		t.Fatalf("seed real .env: %v", err)
	}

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
	if got, err := os.ReadFile(filepath.Join(worktree, ".env")); err != nil || string(got) != "SANDBOX=1\n" {
		t.Fatalf("copied real .env = %q, %v", got, err)
	}
	if info, err := os.Stat(filepath.Join(worktree, ".planning")); err != nil || !info.IsDir() {
		t.Fatalf("real create_dirs .planning missing: %v", err)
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
	collision := session + "-prefix-collision"
	sandbox.Tmux(t, "new-session", "-d", "-s", collision, "-c", worktree)
	prefixBase := "grove-sandbox-prefix"
	prefixChild := prefixBase + "-child"
	sandbox.Tmux(t, "new-session", "-d", "-s", prefixChild, "-c", worktree)
	client := tmuxx.NewClient(sandbox.TmuxBinary(), sandbox.SocketPath())
	if err := client.KillSession(prefixBase); err == nil {
		t.Fatalf("real tmux prefix-only kill unexpectedly succeeded")
	}
	if !client.SessionExists(prefixChild) {
		t.Fatalf("real tmux prefix-only kill affected %s", prefixChild)
	}
	if err := client.KillSession(prefixChild); err != nil {
		t.Fatalf("real tmux cleanup of prefix test session: %v", err)
	}

	marker := filepath.Join(sandbox.Root(), "launch-marker")
	launchCommand := fmt.Sprintf("printf '%%s\\n' \"$PWD\" > %s; sleep 30", tmuxx.ShellSingleQuote(marker))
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
	waitForFile(t, marker, worktree+"\n")

	_, finishStderr, finishErr := sandbox.RunIn(t, project, bin, "finish", "fix-auth", "--json")
	if finishErr == nil || !strings.Contains(finishStderr, "still has busy agent windows") {
		t.Fatalf("real grove finish should protect the busy agent: err=%v stderr=%s", finishErr, finishStderr)
	}
	sandbox.Tmux(t, "kill-window", "-t", "="+session+":=agent-sandbox")
	_, finishStderr, finishErr = sandbox.RunIn(t, project, bin, "finish", "fix-auth", "--json")
	if finishErr == nil || !strings.Contains(finishStderr, "modified or untracked files") {
		t.Fatalf("real grove finish should protect the copied untracked file: err=%v stderr=%s", finishErr, finishStderr)
	}
	stdout, stderr, err = sandbox.RunIn(t, project, bin, "finish", "fix-auth", "--force", "--json")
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
	sessions, tmuxErrOutput, tmuxErr := sandbox.RunIn(t, sandbox.Root(), "tmux", "-S", sandbox.SocketPath(), "list-sessions", "-F", "#{session_name}")
	if tmuxErr != nil && !strings.Contains(tmuxErrOutput, "no server running") {
		t.Fatalf("real tmux post-finish inspection: %v\nstderr=%s", tmuxErr, tmuxErrOutput)
	}
	if strings.Contains("\n"+sessions+"\n", "\n"+session+"\n") {
		t.Fatalf("real task tmux session still exists: %q", sessions)
	}
	if !strings.Contains("\n"+sessions+"\n", "\n"+collision+"\n") {
		t.Fatalf("prefix-colliding tmux session was affected: %q", sessions)
	}
	sandbox.Tmux(t, "kill-session", "-t", "="+collision)
	worktreeList = sandbox.Git(t, project, "worktree", "list", "--porcelain")
	if strings.Contains(worktreeList, "worktree "+worktree) {
		t.Fatalf("real git worktree remains registered after finish: %q", worktreeList)
	}
}

func waitForFile(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got, err := os.ReadFile(path); err == nil && string(got) == want {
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
