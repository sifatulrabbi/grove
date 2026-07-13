package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

func TestWorkBranchAdoptsExistingLocalBranch(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)
	testutil.RunGit(t, repo, "branch", "nahiyan/review")

	stdout, stderr, err := runCLI(t, []string{"work", "on", "review", "--branch", "nahiyan/review", "--json"})
	if err != nil {
		t.Fatalf("grove work --branch error = %v (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["branch"] != "nahiyan/review" || obj["branch_disposition"] != "adopted" || obj["created"] != true {
		t.Fatalf("result = %v, want adopted branch workspace", obj)
	}
	if obj["fetched"] != false || obj["fast_forwarded"] != false {
		t.Fatalf("result = %v, want local-only adoption", obj)
	}
	if got := filepath.Clean(obj["path"].(string)); got != filepath.Join(repo, ".worktrees", "repo-review") {
		t.Fatalf("path = %q", got)
	}
}

func TestWorkJSONReturnsStructuredBranchErrors(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	stdout, _, err := runCLI(t, []string{"work", "on", "missing", "--branch", "nahiyan/missing", "--json"})
	if err == nil {
		t.Fatal("grove work --branch error = nil, want missing branch failure")
	}
	obj := decodeJSONObject(t, stdout)
	if obj["code"] != "branch_not_found" {
		t.Fatalf("error object = %v, want branch_not_found", obj)
	}
	commands, ok := obj["suggested_commands"].([]any)
	if !ok || len(commands) == 0 || !strings.Contains(commands[0].(string), "grove work on missing") {
		t.Fatalf("suggested_commands = %v", obj["suggested_commands"])
	}

	testutil.RunGit(t, repo, "branch", "nahiyan/review")
	stdout, _, err = runCLI(t, []string{"work", "on", "review", "--json"})
	if err == nil {
		t.Fatal("grove work collision error = nil")
	}
	obj = decodeJSONObject(t, stdout)
	if obj["code"] != "branch_leaf_collision" {
		t.Fatalf("collision object = %v", obj)
	}
	stdout, stderr, err := runCLI(t, []string{"work", "on", "review", "--force-new-branch", "--json"})
	if err != nil {
		t.Fatalf("forced work error = %v (stderr=%s)", err, stderr)
	}
	obj = decodeJSONObject(t, stdout)
	if obj["branch"] != "sifatul/review" || obj["branch_disposition"] != "created" {
		t.Fatalf("forced result = %v", obj)
	}
}

func TestWorkBranchFlagsAreMutuallyExclusive(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"work", "on", "review", "--branch", "nahiyan/review", "--force-new-branch"})
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("error = %v, want mutual exclusion", err)
	}
}
