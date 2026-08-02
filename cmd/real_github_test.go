package cmd

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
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
	if !githubSandboxOwnerAllowed(owner, os.Getenv("GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST")) {
		t.Fatalf("GROVE_GITHUB_SANDBOX_OWNER %q is not in GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST", owner)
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
	if sandbox.GhBinary() == "" {
		t.Skip("real GitHub integration requires a system gh binary")
	}
	projectName := "grove-real-sbx-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	repo := filepath.Join(sandbox.Projects(), projectName)
	target := owner + "/" + projectName
	githubEnv := overrideEnv(sandbox.Env(),
		"GH_TOKEN="+token,
		"GH_HOST=github.com",
		"GIT_CONFIG_GLOBAL="+filepath.Join(sandbox.ConfigHome(), "gitconfig"),
	)
	t.Logf("real GitHub sandbox repository: %s", target)

	if output, err := runGitHubCLI(githubEnv, sandbox.Root(), sandbox.GhBinary(), "auth", "status"); err != nil {
		t.Fatalf("real GitHub authentication preflight failed: %v\n%s", err, output)
	}
	if stdout, stderr, err := sandbox.RunInGitHubEnv(t, sandbox.Root(), githubEnv, sandbox.GhBinary(), "auth", "setup-git", "--hostname", "github.com"); err != nil {
		t.Fatalf("real GitHub Git credential setup failed: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}

	// A generated name must not already exist. If this check cannot complete,
	// fail before creating anything rather than treating an auth error as a
	// clean name check.
	exists, err := githubRepositoryExists(githubEnv, sandbox.Root(), sandbox.GhBinary(), target)
	if err != nil {
		t.Fatalf("real GitHub repository preflight failed for %s: %v", target, err)
	}
	if exists {
		t.Fatalf("generated GitHub sandbox repository already exists: %s", target)
	}

	manifest := writeGitHubCleanupManifest(t, target, projectName)
	var publishAttempted atomic.Bool
	var publishing atomic.Bool
	testutil.InstallInterruptCleanup(t, func() {
		if !publishing.Load() {
			_, _ = cleanupGitHubRepositoryIfOwned(githubEnv, sandbox.Root(), sandbox.GhBinary(), target, projectName)
		}
		sandbox.Cleanup()
	})
	// The name was proven absent immediately before the mutation and is
	// generated with nanosecond uniqueness. We only delete after an actual
	// publish attempt, and only after probing that exact repository exists.
	t.Cleanup(func() {
		if !publishAttempted.Load() {
			_ = os.Remove(manifest)
			return
		}
		cleaned, err := cleanupGitHubRepositoryIfOwned(githubEnv, sandbox.Root(), sandbox.GhBinary(), target, projectName)
		if err != nil {
			t.Errorf("real GitHub sandbox cleanup for %s: %v; manifest=%s", target, err, manifest)
			return
		}
		if cleaned {
			_ = os.Remove(manifest)
		}
	})

	sandbox.WriteConfig(t, fmt.Sprintf(`
default_profile = "personal"

[profiles.personal]
root = %s

[profiles.personal.publish]
owner = %q
visibility = "private"
`, strconv.Quote(sandbox.Projects()), owner))
	sandbox.InitUnbornRepoWithMarker(t, repo, projectName)

	publishAttempted.Store(true)
	publishing.Store(true)
	stdout, stderr, err := sandbox.RunInGitHubEnv(t, repo, githubEnv, bin, "publish", "--json")
	publishing.Store(false)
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
	if owned, err := githubRepositoryHasMarker(githubEnv, sandbox.Root(), sandbox.GhBinary(), target, projectName); err != nil {
		t.Fatalf("real GitHub marker verification failed: %v", err)
	} else if !owned {
		t.Fatalf("real GitHub repository does not contain the unique ownership marker")
	}

	remote := strings.TrimSpace(sandbox.Git(t, repo, "remote", "get-url", "origin"))
	if !strings.Contains(remote, target) {
		t.Fatalf("real GitHub origin = %q, want it to contain %q", remote, target)
	}
	stdout, stderr, err = sandbox.RunInGitHubEnv(t, repo, githubEnv, sandbox.GitBinary(), "ls-remote", "--heads", "origin")
	if err != nil {
		t.Fatalf("real GitHub ls-remote: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "refs/heads/main") {
		t.Fatalf("real GitHub remote refs = %q, want main", stdout)
	}
	metadata, err := runGitHubCLI(githubEnv, sandbox.Root(), sandbox.GhBinary(), "repo", "view", target, "--json", "isPrivate,url,defaultBranchRef")
	if err != nil {
		t.Fatalf("real GitHub repository verification failed: %v\n%s", err, metadata)
	}
	var remoteMetadata struct {
		IsPrivate     bool   `json:"isPrivate"`
		URL           string `json:"url"`
		DefaultBranch struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
	}
	if err := json.Unmarshal([]byte(metadata), &remoteMetadata); err != nil {
		t.Fatalf("real GitHub metadata = %q: %v", metadata, err)
	}
	if !remoteMetadata.IsPrivate || remoteMetadata.URL == "" || remoteMetadata.DefaultBranch.Name != "main" {
		t.Fatalf("real GitHub metadata = %+v, want private main repository", remoteMetadata)
	}
}

var githubNotFoundStatus = regexp.MustCompile(`(?m)^HTTP/[^ ]+\s+404\b`)

func runGitHubCLI(env []string, dir, binary string, args ...string) (string, error) {
	cmd := exec.Command(binary, args...)
	cmd.Env = env
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func githubRepositoryExists(env []string, dir, binary, target string) (bool, error) {
	output, err := runGitHubCLI(env, dir, binary, "api", "--include", "repos/"+target)
	if err == nil {
		return true, nil
	}
	if githubNotFoundStatus.MatchString(output) {
		return false, nil
	}
	return false, fmt.Errorf("gh api preflight: %w: %s", err, strings.TrimSpace(output))
}

func cleanupGitHubRepository(env []string, dir, binary, target, marker string) error {
	exists, err := githubRepositoryExists(env, dir, binary, target)
	if err != nil {
		return fmt.Errorf("cannot determine whether repository still exists: %w", err)
	}
	if !exists {
		return nil
	}
	owned, err := githubRepositoryHasMarker(env, dir, binary, target, marker)
	if err != nil {
		return fmt.Errorf("cannot revalidate repository ownership: %w", err)
	}
	if !owned {
		return fmt.Errorf("refusing to delete repository without the expected ownership marker")
	}
	if output, err := runGitHubCLI(env, dir, binary, "repo", "delete", target, "--yes"); err != nil {
		return fmt.Errorf("gh repo delete: %w: %s", err, strings.TrimSpace(output))
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		exists, err = githubRepositoryExists(env, dir, binary, target)
		if err != nil {
			return fmt.Errorf("verify deletion: %w", err)
		}
		if !exists {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("repository still exists after deletion")
}

func cleanupGitHubRepositoryIfOwned(env []string, dir, binary, target, marker string) (bool, error) {
	exists, err := githubRepositoryExists(env, dir, binary, target)
	if err != nil {
		return false, fmt.Errorf("cannot determine whether repository still exists: %w", err)
	}
	if !exists {
		return true, nil
	}
	owned, err := githubRepositoryHasMarker(env, dir, binary, target, marker)
	if err != nil {
		return false, err
	}
	if !owned {
		return false, nil
	}
	return true, cleanupGitHubRepository(env, dir, binary, target, marker)
}

func githubRepositoryHasMarker(env []string, dir, binary, target, marker string) (bool, error) {
	if repo := target[strings.LastIndexByte(target, '/')+1:]; repo != marker {
		return false, fmt.Errorf("marker %q is not bound to repository %q", marker, repo)
	}
	encoded, err := runGitHubCLI(env, dir, binary, "api", "repos/"+target+"/contents/README.md", "--jq", ".content")
	if err != nil {
		return false, fmt.Errorf("read README marker: %w: %s", err, strings.TrimSpace(encoded))
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(encoded), ""))
	if err != nil {
		return false, fmt.Errorf("decode README marker: %w", err)
	}
	expected := "GROVE_REAL_GITHUB_MARKER=" + marker
	for _, line := range strings.Split(string(decoded), "\n") {
		if line == expected {
			return true, nil
		}
	}
	return false, nil
}

func writeGitHubCleanupManifest(t *testing.T, target, marker string) string {
	t.Helper()
	dir := filepath.Join(os.TempDir(), "grove-real-github-cleanup")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create GitHub cleanup manifest directory: %v", err)
	}
	path := filepath.Join(dir, strings.ReplaceAll(target, "/", "--")+".txt")
	if err := os.WriteFile(path, []byte(target+"\nGROVE_REAL_GITHUB_MARKER="+marker+"\n"), 0o600); err != nil {
		t.Fatalf("write GitHub cleanup manifest: %v", err)
	}
	return path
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

func githubSandboxOwnerAllowed(owner, allowlist string) bool {
	for _, candidate := range strings.Split(allowlist, ",") {
		if strings.TrimSpace(candidate) == owner {
			return true
		}
	}
	return false
}
