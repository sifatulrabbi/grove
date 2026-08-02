package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// TestRealGitHubPublish uses the real gh CLI and the real GitHub API. It is
// opt-in because it creates and deletes a private repository in the explicitly
// configured sandbox owner. The generated name is unique and cleanup is
// registered before any remote mutation begins.
func TestRealGitHubPublish(t *testing.T) {
	if os.Getenv("GROVE_REAL_GITHUB") != "1" {
		t.Skip("set GROVE_REAL_GITHUB=1 to run real GitHub integration")
	}
	owner := strings.TrimSpace(os.Getenv("GROVE_GITHUB_SANDBOX_OWNER"))
	if owner == "" {
		t.Fatal("GROVE_GITHUB_SANDBOX_OWNER must identify a dedicated GitHub sandbox owner")
	}
	if !safeGitHubOwner(owner) {
		t.Fatalf("unsafe GROVE_GITHUB_SANDBOX_OWNER %q", owner)
	}
	if _, err := exec.LookPath("gh"); err != nil {
		t.Skip("real GitHub integration requires gh")
	}
	token := os.Getenv("GH_TOKEN")
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}
	if token == "" {
		t.Fatal("real GitHub integration requires GH_TOKEN or GITHUB_TOKEN")
	}

	bin := e2eBinary(t)
	sandbox := testutil.NewRealSandbox(t)
	projectName := "grove-real-sbx-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	repo := filepath.Join(sandbox.Projects, projectName)
	target := owner + "/" + projectName
	githubEnv := overrideEnv(sandbox.Env(), "GH_TOKEN="+token, "GH_HOST=github.com")
	t.Logf("real GitHub sandbox repository: %s", target)

	auth := exec.Command("gh", "auth", "status")
	auth.Env = githubEnv
	auth.Dir = sandbox.Root
	if output, err := auth.CombinedOutput(); err != nil {
		t.Fatalf("real GitHub authentication preflight failed: %v\n%s", err, output)
	}

	// A generated name must not already exist. If this check cannot complete,
	// fail before creating anything rather than treating an auth error as a
	// clean name check.
	view := exec.Command("gh", "repo", "view", target, "--json", "name")
	view.Env = githubEnv
	view.Dir = sandbox.Root
	if err := view.Run(); err == nil {
		t.Fatalf("generated GitHub sandbox repository already exists: %s", target)
	}

	// Cleanup is always registered for the exact generated repository. A
	// not-found result is harmless; any repository created by this test is
	// removed even if a later assertion fails.
	t.Cleanup(func() {
		deleteCmd := exec.Command("gh", "repo", "delete", target, "--yes")
		deleteCmd.Env = githubEnv
		deleteCmd.Dir = sandbox.Root
		_ = deleteCmd.Run()
	})

	sandbox.WriteConfig(t, fmt.Sprintf(`
default_profile = "personal"

[profiles.personal]
root = %s

[profiles.personal.publish]
owner = %q
visibility = "private"
`, strconv.Quote(sandbox.Projects), owner))
	sandbox.InitUnbornRepo(t, repo)

	stdout, stderr, err := sandbox.RunInEnv(t, repo, githubEnv, bin, "publish", "--json")
	if err != nil {
		t.Fatalf("real grove publish: %v\nstdout=%s\nstderr=%s\ntarget=%s", err, stdout, stderr, target)
	}
	var result publishResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("real grove publish JSON = %q: %v", stdout, err)
	}
	if result.Repo != target || !result.Private || !result.InitialCommit || !result.Pushed {
		t.Fatalf("real grove publish result = %+v, want private pushed %s", result, target)
	}

	remote := strings.TrimSpace(sandbox.Git(t, repo, "remote", "get-url", "origin"))
	if !strings.Contains(remote, target) {
		t.Fatalf("real GitHub origin = %q, want it to contain %q", remote, target)
	}
	refs := sandbox.Git(t, repo, "ls-remote", "--heads", "origin")
	if !strings.Contains(refs, "refs/heads/main") {
		t.Fatalf("real GitHub remote refs = %q, want main", refs)
	}
}

func safeGitHubOwner(owner string) bool {
	if owner == "" || len(owner) > 39 {
		return false
	}
	for i, r := range owner {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || (i > 0 && r == '-') {
			continue
		}
		return false
	}
	return owner[0] != '-' && owner[len(owner)-1] != '-'
}
