package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// Shrink the folder-trust watcher's polling so the command-layer tests never
// incur real multi-second waits. This runs only in the test binary; the
// production grove binary keeps the package defaults (400ms / trust_prompt_wait
// seconds).
func init() {
	trustPollInterval = 1 * time.Millisecond
	trustPollTimeoutOverride = 50 * time.Millisecond
}

// This file integration-tests grove's command layer end to end, in-process,
// against real fixture git repositories and real fixture $HOME/$XDG_CONFIG_HOME
// trees created under the module's .tmp/ directory (via testutil.ItestDir).
// It never touches the real ~/projects, ~/work, or ~/.config/grove, and the
// --tmux path uses a fake tmux binary stub (testutil.NewFakeTmux) rather than
// a real tmux server.
//
// runCLI executes a fresh command tree in-process (rather than exec'ing a
// separately built binary) so that `go test -cover` attributes coverage to
// this package. Because runNew/runWorktree write directly to os.Stdout and
// os.Stderr instead of cmd.OutOrStdout()/ErrOrStderr(), capturing their
// output requires redirecting those process-wide streams; none of the tests
// below call t.Parallel() as a result (they also use t.Setenv/t.Chdir, which
// panic under a parallel ancestor).

// runCLI runs grove's command tree with args against a fresh *cobra.Command
// (see newRootCmd), capturing stdout/stderr.
func runCLI(t *testing.T, args []string) (stdout, stderr string, runErr error) {
	t.Helper()

	oldStdout, oldStderr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout, os.Stderr = outW, errW

	var outBuf, errBuf bytes.Buffer
	outDone := make(chan struct{})
	errDone := make(chan struct{})
	go func() { io.Copy(&outBuf, outR); close(outDone) }()
	go func() { io.Copy(&errBuf, errR); close(errDone) }()

	root := newRootCmd()
	root.SetArgs(args)
	runErr = root.Execute()

	os.Stdout, os.Stderr = oldStdout, oldStderr
	outW.Close()
	errW.Close()
	<-outDone
	<-errDone
	return outBuf.String(), errBuf.String(), runErr
}

// fakeHome creates an isolated $HOME under a fresh .tmp/ fixture directory
// and points both $HOME and $XDG_CONFIG_HOME at it, so config.Load() and
// tilde expansion never touch the real user's files.
func fakeHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(testutil.ItestDir(t), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return home
}

// writeConfig writes a grove config.toml under home's XDG_CONFIG_HOME.
func writeConfig(t *testing.T, home, content string) {
	t.Helper()
	dir := filepath.Join(home, ".config", "grove")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertIsDir(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("expected directory %s to exist: %v", path, err)
	}
	if !info.IsDir() {
		t.Fatalf("%s exists but is not a directory", path)
	}
}

func assertIsFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("expected file %s to exist: %v", path, err)
	}
	if info.IsDir() {
		t.Fatalf("%s exists but is a directory", path)
	}
}

func assertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Errorf("%s exists, want it absent", path)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if string(b) != want {
		t.Errorf("%s content = %q, want %q", path, string(b), want)
	}
}

// ---------------------------------------------------------------------------
// grove new
// ---------------------------------------------------------------------------

func TestNewDefaultPath(t *testing.T) {
	home := fakeHome(t)
	testutil.NewFakeTmux(t)

	stdout, stderr, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err != nil {
		t.Fatalf("grove new error = %v (stderr=%s)", err, stderr)
	}

	want := filepath.Join(home, "projects", "myapp")
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if !strings.Contains(stderr, "created project at "+want) {
		t.Errorf("stderr = %q, want it to mention the created path", stderr)
	}
	assertIsDir(t, want)
	assertIsDir(t, filepath.Join(want, ".git"))
	assertIsFile(t, filepath.Join(want, "README.md"))
}

func TestNewStdoutIsExactlyThePath(t *testing.T) {
	fakeHome(t)
	testutil.NewFakeTmux(t)

	stdout, stderr, err := runCLI(t, []string{"new", "cleanpath", "at", "personal"})
	if err != nil {
		t.Fatalf("grove new error = %v", err)
	}
	// stdout must carry nothing but the path (so `cd "$(grove new x)"` works);
	// all human-readable logging goes to stderr instead.
	if strings.Count(stdout, "\n") != 1 {
		t.Errorf("stdout = %q, want exactly one line", stdout)
	}
	if strings.Contains(stdout, "created") {
		t.Errorf("stdout = %q, want no log text on stdout", stdout)
	}
	if !strings.Contains(stderr, "created") {
		t.Errorf("stderr = %q, want log text on stderr", stderr)
	}
}

func TestNewWorkExplicitCompany(t *testing.T) {
	home := fakeHome(t)

	stdout, _, err := runCLI(t, []string{"new", "myapp", "--work=acme"})
	if err != nil {
		t.Fatalf("grove new --work=acme error = %v", err)
	}

	want := filepath.Join(home, "work", "acme", "repos", "myapp")
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	assertIsDir(t, want)
}

func TestNewWorkBareUsesDefaultCompany(t *testing.T) {
	home := fakeHome(t)
	writeConfig(t, home, "default_company = \"acme\"\n")

	stdout, _, err := runCLI(t, []string{"new", "myapp", "--work"})
	if err != nil {
		t.Fatalf("grove new --work error = %v", err)
	}

	want := filepath.Join(home, "work", "acme", "repos", "myapp")
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestNewWorkBareNoDefaultCompanyErrors(t *testing.T) {
	home := fakeHome(t)
	// Explicitly override the built-in default_company ("sequesto") to
	// empty, so bare --work has nothing to fall back to.
	writeConfig(t, home, "default_company = \"\"\n")

	_, _, err := runCLI(t, []string{"new", "myapp", "--work"})
	if err == nil {
		t.Fatal("grove new --work error = nil, want error when default_company is empty")
	}
	if !strings.Contains(err.Error(), "--work") {
		t.Errorf("error = %v, want it to mention --work", err)
	}
}

func TestNewExistingNonEmptyTargetErrors(t *testing.T) {
	home := fakeHome(t)
	target := filepath.Join(home, "projects", "myapp")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err == nil {
		t.Fatal("grove new error = nil, want error for an existing non-empty target")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("error = %v, want it to mention already existing", err)
	}
}

func TestNewExistingEmptyTargetSucceeds(t *testing.T) {
	home := fakeHome(t)
	testutil.NewFakeTmux(t)
	target := filepath.Join(home, "projects", "myapp")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := runCLI(t, []string{"new", "myapp", "at", "personal"})
	if err != nil {
		t.Fatalf("grove new error = %v, want success for an existing but empty target", err)
	}
	if got := strings.TrimSpace(stdout); got != target {
		t.Errorf("stdout = %q, want %q", got, target)
	}
	assertIsFile(t, filepath.Join(target, "README.md"))
}

// ---------------------------------------------------------------------------
// grove worktree --new
// ---------------------------------------------------------------------------

// fixtureRepo builds a git repository under a fresh .tmp/ fixture with an
// initial commit plus files that copy_patterns should and should not match,
// including nested paths and directories that must be excluded from the
// recursive scan (.git is implicit; node_modules is explicit).
func fixtureRepo(t *testing.T) (home, repo string) {
	t.Helper()
	testutil.RequireGit(t)
	home = fakeHome(t)

	root := filepath.Dir(home) // sibling of home, inside the same itest fixture dir
	repo = filepath.Join(root, "myrepo")
	testutil.InitGitRepo(t, repo)

	write := func(rel, content string) {
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "root-env")
	write(".env.local", "root-env-local")
	write("CLAUDE.local.md", "notes")
	write("nested/dir/.env", "nested-env")
	write("node_modules/pkg/.env", "dep-env") // must be excluded
	write("README.md", "not matched")

	return home, repo
}

// cleanFixtureRepo builds a minimal git repo (just the initial commit) whose
// basename is "repo", with an isolated fake HOME. Because the default
// copy_patterns match nothing here, a worktree created from it has no copied
// untracked files -- so `git worktree remove` succeeds without --force. This is
// the fixture the clean-removal (--rm) tests need; fixtureRepo deliberately
// seeds untracked files (.env.local, CLAUDE.local.md) that make git refuse a
// non-forced remove, which is the correct real-world behaviour.
func cleanFixtureRepo(t *testing.T) (home, repo string) {
	t.Helper()
	testutil.RequireGit(t)
	home = fakeHome(t)
	repo = filepath.Join(testutil.ItestDir(t), "repo")
	testutil.InitGitRepo(t, repo)
	return home, repo
}

func TestWorktreeNewFullFlow(t *testing.T) {
	home, repo := fixtureRepo(t)
	_ = home

	t.Chdir(repo)
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "fix-auth"})
	if err != nil {
		t.Fatalf("grove worktree --new error = %v (stderr=%s)", err, stderr)
	}

	wt := filepath.Join(repo, ".worktrees", "myrepo-fix-auth")
	if got := strings.TrimSpace(stdout); got != wt {
		t.Errorf("stdout = %q, want %q", got, wt)
	}
	assertIsDir(t, wt)

	// Branch uses the default branch_prefix.
	if ok, err := branchExists(t, repo, "sifatul/fix-auth"); err != nil || !ok {
		t.Errorf("branch sifatul/fix-auth should exist, got %v, %v", ok, err)
	}

	// copy_patterns: matched files present with original content, including
	// nested paths; node_modules content excluded.
	assertFileContent(t, filepath.Join(wt, ".env"), "root-env")
	assertFileContent(t, filepath.Join(wt, ".env.local"), "root-env-local")
	assertFileContent(t, filepath.Join(wt, "CLAUDE.local.md"), "notes")
	assertFileContent(t, filepath.Join(wt, "nested", "dir", ".env"), "nested-env")
	// README.md and .git are present too, but via git's own worktree
	// checkout (README.md is a tracked file; .git is the worktree's link
	// back to the main repo) -- not via fsx's copy scan. node_modules is
	// untracked in the source repo, so it never reaches the worktree at all.
	assertIsFile(t, filepath.Join(wt, "README.md"))
	assertIsFile(t, filepath.Join(wt, ".git")) // worktree's gitdir link, not a directory
	assertMissing(t, filepath.Join(wt, "node_modules"))

	// create_dirs scaffold (defaults).
	assertIsDir(t, filepath.Join(wt, ".planning"))
	assertIsDir(t, filepath.Join(wt, ".tmp"))
}

// TestWorktreeNewLeavesGitStatusClean uses a minimal fixture (just the
// initial commit, no extra untracked fixture files) to isolate the one thing
// under test: since .worktrees/ now lives inside the repo, grove must add it
// to .git/info/exclude so it never shows up as untracked.
func TestWorktreeNewLeavesGitStatusClean(t *testing.T) {
	testutil.RequireGit(t)
	fakeHome(t)
	repo := filepath.Join(testutil.ItestDir(t), "repo")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)

	if _, stderr, err := runCLI(t, []string{"worktree", "--new", "fix-auth"}); err != nil {
		t.Fatalf("grove worktree --new error = %v (stderr=%s)", err, stderr)
	}

	if status := testutil.RunGit(t, repo, "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("git status --porcelain in source repo = %q, want empty (.worktrees/ must be locally ignored)", status)
	}
}

// TestWorktreeNewDoesNotCopyFromOtherWorktrees is a regression test for the
// copy-scan exclusion of .worktrees/: since worktrees now live inside the
// repo, a previously created worktree's copy-pattern files (e.g. .env) must
// never be picked up by the recursive scan and re-copied into a new
// worktree.
func TestWorktreeNewDoesNotCopyFromOtherWorktrees(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	oldEnv := filepath.Join(repo, ".worktrees", "old", ".env")
	if err := os.MkdirAll(filepath.Dir(oldEnv), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldEnv, []byte("old-worktree-env"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "brand-new"})
	if err != nil {
		t.Fatalf("grove worktree --new error = %v (stderr=%s)", err, stderr)
	}
	wt := strings.TrimSpace(stdout)

	// The copy scan must skip .worktrees/ entirely, so nothing from the old
	// worktree (in particular its .env) leaks into the new one.
	assertMissing(t, filepath.Join(wt, ".worktrees"))
	assertMissing(t, filepath.Join(wt, "old", ".env"))

	// The new worktree still gets its own .env copied from the repo root,
	// with the source repo's content, not the old worktree's.
	assertFileContent(t, filepath.Join(wt, ".env"), "root-env")
}

func TestWorktreeNewIdempotentReRun(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "idempotent"}); err != nil {
		t.Fatalf("first run error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "myrepo-idempotent")
	assertIsDir(t, wt)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "idempotent"})
	if err != nil {
		t.Fatalf("second run error = %v (stderr=%s)", err, stderr)
	}
	if got := strings.TrimSpace(stdout); got != wt {
		t.Errorf("stdout = %q, want %q", got, wt)
	}
	if !strings.Contains(stderr, "already exists") {
		t.Errorf("stderr = %q, want it to mention the worktree already existing", stderr)
	}
	// Still exactly one worktree registered for the branch/dir (no duplicate
	// creation attempt).
	assertIsDir(t, wt)
	assertFileContent(t, filepath.Join(wt, ".env"), "root-env")
}

func TestWorktreeNewInvalidSlugErrors(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree", "--new", "bad slug"})
	if err == nil {
		t.Fatal("grove worktree --new error = nil, want error for an invalid slug")
	}
}

func TestWorktreeNewNotARepoErrors(t *testing.T) {
	testutil.RequireGit(t)
	fakeHome(t)
	// Outside .tmp/ deliberately: the module's own repo root has a .git dir
	// (even uncommitted), so a plain subdirectory under .tmp/ would resolve
	// to it as an ancestor instead of exercising the "not a repo" path.
	dir := t.TempDir()
	t.Chdir(dir)

	_, _, err := runCLI(t, []string{"worktree", "--new", "whatever"})
	if err == nil {
		t.Fatal("grove worktree --new error = nil, want error outside a git repository")
	}
}

func TestWorktreeNewFromNestedSubdir(t *testing.T) {
	_, repo := fixtureRepo(t)
	nested := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nested)

	stdout, _, err := runCLI(t, []string{"worktree", "--new", "from-nested"})
	if err != nil {
		t.Fatalf("grove worktree --new error = %v", err)
	}
	want := filepath.Join(repo, ".worktrees", "myrepo-from-nested")
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestWorktreeNewConfigOverridesTakeEffect(t *testing.T) {
	home, repo := fixtureRepo(t)
	writeConfig(t, home, `
branch_prefix = "wip/"
create_dirs   = ["scratch"]
copy_patterns = ["*.secret"]
`)
	if err := os.WriteFile(filepath.Join(repo, "creds.secret"), []byte("shh"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"worktree", "--new", "feature"})
	if err != nil {
		t.Fatalf("grove worktree --new error = %v", err)
	}

	wt := filepath.Join(repo, ".worktrees", "myrepo-feature")

	if ok, err := branchExists(t, repo, "wip/feature"); err != nil || !ok {
		t.Errorf("branch wip/feature should exist, got %v, %v", ok, err)
	}
	if ok, _ := branchExists(t, repo, "sifatul/feature"); ok {
		t.Error("branch sifatul/feature should not exist when branch_prefix is overridden")
	}

	// copy_patterns fully replaced: only *.secret is copied, not the
	// defaults (.env, CLAUDE.local.md).
	assertFileContent(t, filepath.Join(wt, "creds.secret"), "shh")
	assertMissing(t, filepath.Join(wt, ".env"))
	assertMissing(t, filepath.Join(wt, "CLAUDE.local.md"))

	// create_dirs fully replaced: only "scratch", not the defaults.
	assertIsDir(t, filepath.Join(wt, "scratch"))
	assertMissing(t, filepath.Join(wt, ".planning"))
	assertMissing(t, filepath.Join(wt, ".tmp"))
}

func TestWorktreeNewExistingBranchReused(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.RunGit(t, repo, "branch", "sifatul/pre-existing")

	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"worktree", "--new", "pre-existing"})
	if err != nil {
		t.Fatalf("grove worktree --new error = %v", err)
	}

	wt := filepath.Join(repo, ".worktrees", "myrepo-pre-existing")
	assertIsDir(t, wt)
	if ok, err := branchExists(t, repo, "sifatul/pre-existing"); err != nil || !ok {
		t.Errorf("branch sifatul/pre-existing should exist, got %v, %v", ok, err)
	}
}

// ---------------------------------------------------------------------------
// grove worktree --new --tmux
// ---------------------------------------------------------------------------

func TestWorktreeNewTmuxCreatesSessionAndWindowsNoAttach(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	wt := filepath.Join(repo, ".worktrees", "myrepo-tmuxy")
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "tmuxy", "--tmux"})
	if err != nil {
		t.Fatalf("grove worktree --new --tmux error = %v (stderr=%s)", err, stderr)
	}

	wantSession := "proj-myrepo-tmuxy"
	wantLines := []string{
		"has-session -t =" + wantSession, // exact-match probe before creating
		"new-session -d -s " + wantSession + " -n edit -c " + wt,
		"new-window -t =" + wantSession + " -n shell -c " + wt,
		"new-window -t =" + wantSession + " -n server -c " + wt,
		"new-window -t =" + wantSession + " -n claude -c " + wt,
	}
	got := ft.Lines(t)
	if len(got) != len(wantLines) {
		t.Fatalf("tmux invocations = %v, want %v", got, wantLines)
	}
	for i := range wantLines {
		if got[i] != wantLines[i] {
			t.Errorf("invocation[%d] = %q, want %q", i, got[i], wantLines[i])
		}
	}
	// grove must never attach or switch-client -- it only prepares the
	// session and reports how to attach.
	for _, line := range got {
		if strings.HasPrefix(line, "attach-session") || strings.HasPrefix(line, "switch-client") {
			t.Errorf("unexpected attach call: %q", line)
		}
	}
	if !strings.Contains(stderr, "tmux session ready: "+wantSession) {
		t.Errorf("stderr = %q, want it to mention the session is ready", stderr)
	}
	if got := strings.TrimSpace(stdout); got != wt {
		t.Errorf("stdout = %q, want %q (only the worktree path)", got, wt)
	}
}

func TestWorktreeNewTmuxExistingSessionNotRecreated(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	args := []string{"worktree", "--new", "tmuxy2", "--tmux"}
	if _, _, err := runCLI(t, args); err != nil {
		t.Fatalf("first run error = %v", err)
	}
	_, stderr, err := runCLI(t, args)
	if err != nil {
		t.Fatalf("second run error = %v", err)
	}
	if !strings.Contains(stderr, "already exists") {
		t.Errorf("stderr = %q, want it to mention the tmux session already existing", stderr)
	}

	newSessionCount := 0
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "new-session") {
			newSessionCount++
		}
	}
	if newSessionCount != 1 {
		t.Errorf("new-session was invoked %d times across two runs, want exactly 1", newSessionCount)
	}
}

func TestWorktreeNewTmuxNotInstalledSkipsGracefully(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	t.Chdir(repo)

	wt := filepath.Join(repo, ".worktrees", "myrepo-notmux")
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "notmux", "--tmux"})
	if err != nil {
		t.Fatalf("grove worktree --new --tmux error = %v, want success when tmux is absent (stderr=%s)", err, stderr)
	}
	if !strings.Contains(stderr, "skipping") {
		t.Errorf("stderr = %q, want it to mention skipping session setup", stderr)
	}
	if got := strings.TrimSpace(stdout); got != wt {
		t.Errorf("stdout = %q, want %q", got, wt)
	}
	assertIsDir(t, wt)
}

// ---------------------------------------------------------------------------
// grove worktree --list
// ---------------------------------------------------------------------------

func TestWorktreeListEmptyRepo(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty output for a repo with no grove worktrees", stdout)
	}
}

func TestWorktreeListShowsCreatedWorktrees(t *testing.T) {
	_, repo := fixtureRepo(t)
	// A fake tmux with no live sessions: every worktree here is created without
	// --tmux, so both new columns must read "-" (no session). Using the stub
	// keeps the probe off the real tmux server.
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth"}); err != nil {
		t.Fatalf("worktree --new fix-auth error = %v", err)
	}
	if _, _, err := runCLI(t, []string{"worktree", "--new", "add-tests"}); err != nil {
		t.Fatalf("worktree --new add-tests error = %v", err)
	}

	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}

	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout lines = %v, want 2", lines)
	}

	want := map[string]string{
		"fix-auth":  "fix-auth\tsifatul/fix-auth\t" + filepath.Join(repo, ".worktrees", "myrepo-fix-auth") + "\t-\t-",
		"add-tests": "add-tests\tsifatul/add-tests\t" + filepath.Join(repo, ".worktrees", "myrepo-add-tests") + "\t-\t-",
	}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			t.Fatalf("line %q, want exactly 5 tab-separated fields (title, branch, path, session, claude)", line)
		}
		w, ok := want[fields[0]]
		if !ok {
			t.Fatalf("unexpected title %q in line %q", fields[0], line)
		}
		if line != w {
			t.Errorf("line = %q, want %q", line, w)
		}
		delete(want, fields[0])
	}
	if len(want) != 0 {
		t.Errorf("missing expected entries: %v", want)
	}
}

func TestWorktreeListExcludesWorktreeOutsideDotWorktrees(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth"}); err != nil {
		t.Fatalf("worktree --new fix-auth error = %v", err)
	}
	// Register a second worktree directly via git, outside .worktrees/,
	// bypassing grove entirely.
	outside := filepath.Join(filepath.Dir(repo), "manual-worktree")
	testutil.RunGit(t, repo, "worktree", "add", "-b", "manual-branch", outside)

	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}
	if strings.Contains(stdout, "manual") {
		t.Errorf("stdout = %q, must not list the worktree created outside .worktrees/", stdout)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("stdout lines = %v, want exactly 1 (only the grove-managed worktree)", lines)
	}
}

// TestWorktreeListFromInsideWorktree is the regression test for the
// wrong-root bug: with the old RepoRoot()/--show-toplevel resolution, running
// --list from inside a linked worktree resolved that worktree's own (empty)
// .worktrees/ and silently returned nothing. It must now return the full set,
// identical to running from the main checkout.
func TestWorktreeListFromInsideWorktree(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth"}); err != nil {
		t.Fatalf("worktree --new fix-auth error = %v", err)
	}
	if _, _, err := runCLI(t, []string{"worktree", "--new", "add-tests"}); err != nil {
		t.Fatalf("worktree --new add-tests error = %v", err)
	}

	// Run --list from INSIDE one of the created worktrees.
	t.Chdir(filepath.Join(repo, ".worktrees", "myrepo-fix-auth"))
	stdout, stderr, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list from inside a worktree error = %v (stderr=%s)", err, stderr)
	}

	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout lines = %v, want 2 (the full set, listed from inside a worktree)", lines)
	}
	got := map[string]bool{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			t.Fatalf("line %q, want exactly 5 tab-separated fields", line)
		}
		got[fields[0]] = true
		// Paths must point under the MAIN root's .worktrees/, not the current
		// worktree's.
		if want := filepath.Join(repo, ".worktrees", "myrepo-"+fields[0]); fields[2] != want {
			t.Errorf("path for %q = %q, want %q (under the MAIN root)", fields[0], fields[2], want)
		}
	}
	if !got["fix-auth"] || !got["add-tests"] {
		t.Errorf("listed titles = %v, want both fix-auth and add-tests", got)
	}
}

// TestWorktreeNewFromInsideWorktree covers the --new from-inside-a-worktree
// matrix: placement (under the MAIN root's .worktrees/, not nested inside the
// current worktree), naming (tmux session after the MAIN repo, not the
// worktree dir), and the copy-source nuance (a copy_patterns file that exists
// only in the CURRENT worktree is copied into the new one).
func TestWorktreeNewFromInsideWorktree(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "first"}); err != nil {
		t.Fatalf("worktree --new first error = %v", err)
	}
	first := filepath.Join(repo, ".worktrees", "myrepo-first")

	// A copy_patterns file (.env.* matches) that lives ONLY in the current
	// worktree, not in the main checkout -- so a successful copy proves the
	// source was the current worktree's toplevel, not the main root.
	if err := os.WriteFile(filepath.Join(first, ".env.secret"), []byte("worktree-only"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run --new from INSIDE the first worktree.
	t.Chdir(first)
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "second", "--tmux"})
	if err != nil {
		t.Fatalf("grove worktree --new from inside a worktree error = %v (stderr=%s)", err, stderr)
	}

	// Placement: under the MAIN root, not nested inside the current worktree.
	wantPath := filepath.Join(repo, ".worktrees", "myrepo-second")
	if got := strings.TrimSpace(stdout); got != wantPath {
		t.Errorf("stdout = %q, want %q (placed under the MAIN root)", got, wantPath)
	}
	assertIsDir(t, wantPath)
	assertMissing(t, filepath.Join(first, ".worktrees"))

	// Naming: session named after the MAIN repo (myrepo), never the worktree.
	wantSession := "proj-myrepo-second"
	sawSession := false
	for _, line := range ft.Lines(t) {
		if strings.Contains(line, wantSession) {
			sawSession = true
		}
		if strings.Contains(line, "proj-first-") {
			t.Errorf("tmux invocation %q names the session after the worktree, want the main repo in %q", line, wantSession)
		}
	}
	if !sawSession {
		t.Errorf("tmux invocations = %v, want the session named %q", ft.Lines(t), wantSession)
	}

	// Copy source: the file that existed only in the current worktree is copied
	// into the new worktree (and .git being a file in the current worktree does
	// not trip the copy scan).
	assertFileContent(t, filepath.Join(wantPath, ".env.secret"), "worktree-only")
}

func TestWorktreeListJSON(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth"}); err != nil {
		t.Fatalf("worktree --new fix-auth error = %v", err)
	}

	stdout, stderr, err := runCLI(t, []string{"worktree", "--list", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --list --json error = %v (stderr=%s)", err, stderr)
	}

	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout = %q is not a valid JSON array: %v", stdout, err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %v, want 1", entries)
	}
	entry := entries[0]
	wantKeys := []string{"title", "branch", "path", "session", "session_active", "claude_running"}
	if len(entry) != len(wantKeys) {
		t.Errorf("entry = %v, want exactly the keys %v", entry, wantKeys)
	}
	for _, k := range wantKeys {
		if _, ok := entry[k]; !ok {
			t.Errorf("entry = %v, missing key %q", entry, k)
		}
	}
	if entry["title"] != "fix-auth" {
		t.Errorf("title = %v, want %q", entry["title"], "fix-auth")
	}
	if entry["branch"] != "sifatul/fix-auth" {
		t.Errorf("branch = %v, want %q", entry["branch"], "sifatul/fix-auth")
	}
	if entry["path"] != filepath.Join(repo, ".worktrees", "myrepo-fix-auth") {
		t.Errorf("path = %v, want %q", entry["path"], filepath.Join(repo, ".worktrees", "myrepo-fix-auth"))
	}
	// No session was created for this worktree, so session is null and both
	// status flags are false.
	if entry["session"] != nil {
		t.Errorf("session = %v, want null when no tmux session exists", entry["session"])
	}
	if entry["session_active"] != false {
		t.Errorf("session_active = %v, want false when no tmux session exists", entry["session_active"])
	}
	if entry["claude_running"] != false {
		t.Errorf("claude_running = %v, want false when no tmux session exists", entry["claude_running"])
	}
}

func TestWorktreeListJSONEmptyIsEmptyArray(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	stdout, _, err := runCLI(t, []string{"worktree", "--list", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --list --json error = %v", err)
	}
	if got := strings.TrimSpace(stdout); got != "[]" {
		t.Errorf("stdout = %q, want %q for an empty list", got, "[]")
	}
}

// ---------------------------------------------------------------------------
// grove worktree --new --json
// ---------------------------------------------------------------------------

// decodeJSONObject parses stdout as exactly one JSON object with no other
// stdout contamination: the trimmed body must decode fully, and unmarshalling
// into a map surfaces exactly the keys grove printed.
func decodeJSONObject(t *testing.T, stdout string) map[string]any {
	t.Helper()
	trimmed := strings.TrimSpace(stdout)
	if strings.Count(stdout, "\n") != 1 {
		t.Fatalf("stdout = %q, want exactly one line", stdout)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		t.Fatalf("stdout = %q is not valid JSON: %v", stdout, err)
	}
	return obj
}

func TestWorktreeNewJSONFreshCreate(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	stdout, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --json error = %v", err)
	}

	obj := decodeJSONObject(t, stdout)
	wantKeys := []string{"path", "branch", "created", "session", "session_created", "handoff_seeded", "claude_launched", "trust_prompt_accepted"}
	if len(obj) != len(wantKeys) {
		t.Fatalf("object = %v, want exactly the keys %v", obj, wantKeys)
	}
	for _, k := range wantKeys {
		if _, ok := obj[k]; !ok {
			t.Errorf("object = %v, missing key %q", obj, k)
		}
	}
	if obj["trust_prompt_accepted"] != false {
		t.Errorf("trust_prompt_accepted = %v, want false when --open-claude was not passed", obj["trust_prompt_accepted"])
	}

	if obj["path"] != filepath.Join(repo, ".worktrees", "myrepo-fix-auth") {
		t.Errorf("path = %v, want %q", obj["path"], filepath.Join(repo, ".worktrees", "myrepo-fix-auth"))
	}
	if obj["branch"] != "sifatul/fix-auth" {
		t.Errorf("branch = %v, want %q", obj["branch"], "sifatul/fix-auth")
	}
	if obj["created"] != true {
		t.Errorf("created = %v, want true for a fresh worktree", obj["created"])
	}
	if obj["session"] != nil {
		t.Errorf("session = %v, want nil when --tmux was not passed", obj["session"])
	}
	if obj["session_created"] != false {
		t.Errorf("session_created = %v, want false when --tmux was not passed", obj["session_created"])
	}
	if obj["handoff_seeded"] != false {
		t.Errorf("handoff_seeded = %v, want false when --goal was not passed", obj["handoff_seeded"])
	}
	if obj["claude_launched"] != false {
		t.Errorf("claude_launched = %v, want false when --open-claude was not passed", obj["claude_launched"])
	}
}

func TestWorktreeNewJSONReuseIsNotCreated(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "idempotent"}); err != nil {
		t.Fatalf("first run error = %v", err)
	}

	stdout, _, err := runCLI(t, []string{"worktree", "--new", "idempotent", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --json error = %v", err)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["created"] != false {
		t.Errorf("created = %v, want false when the worktree already existed", obj["created"])
	}
}

func TestWorktreeNewJSONWithTmuxFakeSessionCreated(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	stdout, _, err := runCLI(t, []string{"worktree", "--new", "tmuxy", "--tmux", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --tmux --json error = %v", err)
	}
	obj := decodeJSONObject(t, stdout)

	wantSession := "proj-myrepo-tmuxy"
	if obj["session"] != wantSession {
		t.Errorf("session = %v, want %q", obj["session"], wantSession)
	}
	if obj["session_created"] != true {
		t.Errorf("session_created = %v, want true for a freshly created session", obj["session_created"])
	}
}

func TestWorktreeNewJSONWithTmuxAbsentIsNullAndStillSucceeds(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	t.Chdir(repo)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "notmux", "--tmux", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --tmux --json error = %v, want success when tmux is absent (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["session"] != nil {
		t.Errorf("session = %v, want nil when tmux is not on PATH", obj["session"])
	}
	if obj["session_created"] != false {
		t.Errorf("session_created = %v, want false when tmux is not on PATH", obj["session_created"])
	}
}

// ---------------------------------------------------------------------------
// grove worktree --new --open-claude / --goal (slice A)
// ---------------------------------------------------------------------------

// containsLine reports whether any recorded tmux invocation exactly equals want.
func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

// countWithPrefix counts recorded tmux invocations starting with prefix.
func countWithPrefix(lines []string, prefix string) int {
	n := 0
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func TestWorktreeNewOpenClaudeImpliesTmuxAndLaunchesWhenIdle(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// --open-claude without --tmux: it must still prepare a session (implies
	// --tmux) and then launch, since the fresh pane is an idle shell.
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}

	obj := decodeJSONObject(t, stdout)
	if obj["session"] != "proj-myrepo-agent" {
		t.Errorf("session = %v, want proj-myrepo-agent (--open-claude implies --tmux)", obj["session"])
	}
	if obj["claude_launched"] != true {
		t.Errorf("claude_launched = %v, want true when launched into an idle pane", obj["claude_launched"])
	}

	lines := ft.Lines(t)
	if countWithPrefix(lines, "new-session") != 1 {
		t.Errorf("new-session count = %d, want 1 (session prepared)", countWithPrefix(lines, "new-session"))
	}
	// Exactly one literal send-keys line plus one Enter, into the claude window,
	// using the "=" exact-match target.
	target := "=proj-myrepo-agent:=claude"
	q := "'/goal achieve the goal(s) in @.planning/HANDOFF.md'"
	wantLine := "if command -v claude-fable >/dev/null 2>&1; then claude-fable " + q + "; else claude " + q + "; fi"
	if !containsLine(lines, "send-keys -t "+target+" -l "+wantLine) {
		t.Errorf("tmux invocations = %v\nwant a literal send-keys line: %q", lines, "send-keys -t "+target+" -l "+wantLine)
	}
	if !containsLine(lines, "send-keys -t "+target+" Enter") {
		t.Errorf("tmux invocations = %v\nwant a separate Enter send-keys to %q", lines, target)
	}
	// The stderr notice uses the plain (un-prefixed) target for readability.
	if !strings.Contains(stderr, "launched claude in proj-myrepo-agent:claude") {
		t.Errorf("stderr = %q, want it to mention launching claude", stderr)
	}
}

// TestWorktreeNewOpenClaudePlaceholdersAndQuoting is the exact-line assertion:
// a title containing a dot, a kickoff message with all three placeholders and
// an embedded single quote, and non-default command/fallback -- all reproduced
// verbatim with rigorous single-quote escaping.
func TestWorktreeNewOpenClaudePlaceholdersAndQuoting(t *testing.T) {
	home, repo := fixtureRepo(t)
	writeConfig(t, home, `
claude_command  = "my-claude"
claude_fallback = "claude-stable"
kickoff_message = "/start {title} on {branch} at {path} -- it's go time"
`)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	title := "fix.auth" // note the dot
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", title, "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["claude_launched"] != true {
		t.Errorf("claude_launched = %v, want true", obj["claude_launched"])
	}

	wtPath := filepath.Join(repo, ".worktrees", "myrepo-"+title)
	branch := "sifatul/" + title
	// Build the expected line independently of the production helpers, so this
	// pins the exact wire format (including the '\'' single-quote escaping).
	msg := "/start " + title + " on " + branch + " at " + wtPath + " -- it's go time"
	escaped := "'" + strings.ReplaceAll(msg, "'", `'\''`) + "'"
	wantLine := "if command -v my-claude >/dev/null 2>&1; then my-claude " + escaped + "; else claude-stable " + escaped + "; fi"
	target := "=proj-myrepo-fix_auth:=claude"

	if !containsLine(ft.Lines(t), "send-keys -t "+target+" -l "+wantLine) {
		t.Errorf("tmux invocations = %v\nwant literal line: %q", ft.Lines(t), "send-keys -t "+target+" -l "+wantLine)
	}
	// Sanity: the embedded quote was escaped, not left bare inside the wrapper.
	if !strings.Contains(escaped, `it'\''s`) {
		t.Fatalf("test bug: expected escaped message to contain the '\\'' idiom, got %q", escaped)
	}
}

func TestWorktreeNewOpenClaudeBusyPaneSkips(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	// The claude pane is busy (a non-shell command) before we ever run, so the
	// guard must refuse to launch a second Claude.
	ft.SetPaneCommand(t, "node")
	t.Chdir(repo)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v, want success (exit 0) even when the pane is busy (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["claude_launched"] != false {
		t.Errorf("claude_launched = %v, want false when the pane is busy", obj["claude_launched"])
	}
	if !strings.Contains(stderr, "claude already running in proj-myrepo-agent:claude") {
		t.Errorf("stderr = %q, want it to note claude is already running", stderr)
	}
	// Nothing must have been typed into the window.
	if n := countWithPrefix(ft.Lines(t), "send-keys"); n != 0 {
		t.Errorf("send-keys invocations = %d, want 0 when the guard skips the launch", n)
	}
}

func TestWorktreeNewOpenClaudeIdempotentReRun(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Run 1: fresh, idle pane -> session created, claude launched.
	stdout, _, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("first run error = %v", err)
	}
	if obj := decodeJSONObject(t, stdout); obj["claude_launched"] != true {
		t.Errorf("run 1 claude_launched = %v, want true", obj["claude_launched"])
	}

	// Run 2: session reused, and Claude is now running (busy pane) -> no relaunch.
	ft.SetPaneCommand(t, "node")
	stdout2, stderr2, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("second run error = %v (stderr=%s)", err, stderr2)
	}
	obj2 := decodeJSONObject(t, stdout2)
	if obj2["created"] != false {
		t.Errorf("run 2 created = %v, want false (worktree reused)", obj2["created"])
	}
	if obj2["session_created"] != false {
		t.Errorf("run 2 session_created = %v, want false (session reused)", obj2["session_created"])
	}
	if obj2["claude_launched"] != false {
		t.Errorf("run 2 claude_launched = %v, want false (already running)", obj2["claude_launched"])
	}
	// Exactly one launch across both runs.
	if n := countWithPrefix(ft.Lines(t), "send-keys -t =proj-myrepo-agent:=claude -l "); n != 1 {
		t.Errorf("literal send-keys count across both runs = %d, want exactly 1", n)
	}
}

func TestWorktreeNewOpenClaudeTmuxAbsentSkipsGracefully(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	t.Chdir(repo)

	wt := filepath.Join(repo, ".worktrees", "myrepo-agent")
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v, want success when tmux is absent (stderr=%s)", err, stderr)
	}
	if !strings.Contains(stderr, "skipping") {
		t.Errorf("stderr = %q, want it to mention skipping session setup", stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["session"] != nil {
		t.Errorf("session = %v, want nil when tmux is absent", obj["session"])
	}
	if obj["claude_launched"] != false {
		t.Errorf("claude_launched = %v, want false when tmux is absent", obj["claude_launched"])
	}
	assertIsDir(t, wt) // the worktree itself is still created
}

func TestWorktreeNewGoalSeedsHandoff(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--goal", "ship the launcher", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --goal error = %v (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["handoff_seeded"] != true {
		t.Errorf("handoff_seeded = %v, want true", obj["handoff_seeded"])
	}
	// --goal without --open-claude must not launch anything.
	if obj["claude_launched"] != false {
		t.Errorf("claude_launched = %v, want false (no --open-claude)", obj["claude_launched"])
	}

	handoff := filepath.Join(repo, ".worktrees", "myrepo-agent", ".planning", "HANDOFF.md")
	assertIsFile(t, handoff)
	b, err := os.ReadFile(handoff)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "ship the launcher") {
		t.Errorf("HANDOFF.md = %q, want it to contain the goal text", string(b))
	}
	if !strings.Contains(string(b), "## Goal") {
		t.Errorf("HANDOFF.md = %q, want the Goal section heading", string(b))
	}
}

func TestWorktreeNewGoalNeverOverwritesExistingHandoff(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	// First run seeds the note.
	if _, _, err := runCLI(t, []string{"worktree", "--new", "agent", "--goal", "first goal"}); err != nil {
		t.Fatalf("first run error = %v", err)
	}
	handoff := filepath.Join(repo, ".worktrees", "myrepo-agent", ".planning", "HANDOFF.md")
	// Overwrite it with hand-edited content.
	if err := os.WriteFile(handoff, []byte("HAND EDITED, DO NOT CLOBBER\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Re-run with a different goal: the existing note must survive untouched.
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--goal", "second goal", "--json"})
	if err != nil {
		t.Fatalf("second run error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["handoff_seeded"] != false {
		t.Errorf("handoff_seeded = %v, want false when a note already exists", obj["handoff_seeded"])
	}
	assertFileContent(t, handoff, "HAND EDITED, DO NOT CLOBBER\n")
	if !strings.Contains(stderr, "already exists") {
		t.Errorf("stderr = %q, want it to note the handoff already exists", stderr)
	}
}

func TestWorktreeGoalRequiresNew(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree", "--list", "--goal", "x"})
	if err == nil {
		t.Fatal("grove worktree --list --goal error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "--goal") {
		t.Errorf("error = %v, want it to mention --goal", err)
	}
}

func TestWorktreeOpenClaudeRequiresNew(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree", "--list", "--open-claude"})
	if err == nil {
		t.Fatal("grove worktree --list --open-claude error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "--open-claude") {
		t.Errorf("error = %v, want it to mention --open-claude", err)
	}
}

// ---------------------------------------------------------------------------
// grove worktree --new --open-claude: folder-trust watcher
// ---------------------------------------------------------------------------

// enterSends counts send-keys Enter invocations to the given (=-prefixed)
// target -- one is the launch-line Enter; the trust watcher adds at most one.
func enterSends(lines []string, target string) int {
	return countWithPrefix(lines, "send-keys -t "+target+" Enter")
}

// defaultKickoff is the built-in kickoff_message (no placeholders, so it is sent
// verbatim), used to build a realistic launch-line echo below.
const defaultKickoff = "/goal achieve the goal(s) in @.planning/HANDOFF.md"

// launchEchoFrame is the pane content grove's OWN launch line produces the
// instant it is typed: the shell echoes the whole command -- kickoff text and
// all -- before Claude has even booted. Every real capture starts with this, so
// every scripted frame sequence must too. It carries the full kickoff but no
// trust marker and no input-marker (❯) prefix, so the watcher must NOT treat it
// as "ready" (the bug this guards against: matching the bare kickoff substring
// fired on this echo and abandoned the watch before the trust prompt appeared).
func launchEchoFrame() string {
	return "user@host myrepo % if command -v claude-fable >/dev/null 2>&1; then " +
		"claude-fable '" + defaultKickoff + "'; else claude '" + defaultKickoff + "'; fi\n"
}

// trustPromptFrame is a realistic capture of Claude Code's folder-trust screen.
func trustPromptFrame() string {
	return "Do you trust the files in this folder?\n\n  \xe2\x9d\xaf 1. Yes, I trust this folder\n    2. No, exit\n\n  Enter to confirm\n"
}

func TestOpenClaudeAutoAcceptsTrustPrompt(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Frame 0: the launch-line echo the shell prints instantly (realistic --
	// carries the kickoff text but must NOT read as ready). Frame 1: the trust
	// prompt. Frame 2: prompt dismissed (Claude running, no trust marker).
	ft.SetPaneFrames(t,
		launchEchoFrame(),
		trustPromptFrame(),
		"claude is running -- ? for shortcuts\n",
	)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["trust_prompt_accepted"] != true {
		t.Errorf("trust_prompt_accepted = %v, want true", obj["trust_prompt_accepted"])
	}
	if !strings.Contains(stderr, "accepted claude folder-trust prompt") {
		t.Errorf("stderr = %q, want it to log the trust acceptance", stderr)
	}
	// Exactly one Enter beyond the launch-line Enter (the single trust accept).
	target := "=proj-myrepo-agent:=claude"
	if n := enterSends(ft.Lines(t), target); n != 2 {
		t.Errorf("Enter sends to %s = %d, want 2 (launch + one trust accept)", target, n)
	}
	// The watcher had to poll PAST the echo frame to reach the trust prompt.
	if n := countWithPrefix(ft.Lines(t), "capture-pane"); n < 2 {
		t.Errorf("capture-pane count = %d, want >= 2 (must not exit on the launch-echo frame)", n)
	}
}

func TestOpenClaudeReadyPaneExitsWithoutSending(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Frame 0 is the launch-line echo (must not read as ready); frame 1 shows
	// Claude already running (chrome the shell never prints) -> fast exit.
	ft.SetPaneFrames(t,
		launchEchoFrame(),
		"conversation view -- esc to interrupt\n",
	)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["trust_prompt_accepted"] != false {
		t.Errorf("trust_prompt_accepted = %v, want false (already past trust)", obj["trust_prompt_accepted"])
	}
	if strings.Contains(stderr, "accepted claude folder-trust prompt") {
		t.Errorf("stderr = %q, must NOT accept when there is no trust prompt", stderr)
	}
	// No Enter beyond the launch-line Enter.
	target := "=proj-myrepo-agent:=claude"
	if n := enterSends(ft.Lines(t), target); n != 1 {
		t.Errorf("Enter sends to %s = %d, want 1 (launch only; watcher must send nothing)", target, n)
	}
	// The watcher must poll PAST the echo (>= 2 captures) but then exit on the
	// ready frame rather than waiting out the timeout.
	if n := countWithPrefix(ft.Lines(t), "capture-pane"); n < 2 {
		t.Errorf("capture-pane count = %d, want >= 2 (must not exit on the launch-echo frame)", n)
	}
}

func TestOpenClaudeTrustTimeoutSendsNothing(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Frame 0 is the launch-line echo; then unrecognizable content forever
	// (no trust marker, no ready marker) -> the watcher must time out.
	ft.SetPaneFrames(t,
		launchEchoFrame(),
		"..............\n",
	)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (want exit 0 on timeout) (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["trust_prompt_accepted"] != false {
		t.Errorf("trust_prompt_accepted = %v, want false on timeout", obj["trust_prompt_accepted"])
	}
	if strings.Contains(stderr, "accepted claude folder-trust prompt") {
		t.Errorf("stderr = %q, must never accept without the exact trust marker", stderr)
	}
	if !strings.Contains(stderr, "could not determine claude's folder-trust state") {
		t.Errorf("stderr = %q, want a one-line 'could not determine' notice on timeout", stderr)
	}
	target := "=proj-myrepo-agent:=claude"
	if n := enterSends(ft.Lines(t), target); n != 1 {
		t.Errorf("Enter sends to %s = %d, want 1 (launch only; no keys on timeout)", target, n)
	}
}

func TestOpenClaudeTrustWatcherDisabled(t *testing.T) {
	home, repo := fixtureRepo(t)
	writeConfig(t, home, "trust_prompt_wait = 0\n")
	ft := testutil.NewFakeTmux(t)
	// Even if the trust prompt were showing (after the usual launch echo), a
	// disabled watcher must never capture the pane at all.
	ft.SetPaneFrames(t, launchEchoFrame(), trustPromptFrame())
	t.Chdir(repo)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["claude_launched"] != true {
		t.Errorf("claude_launched = %v, want true (launch still happens with the watcher disabled)", obj["claude_launched"])
	}
	if obj["trust_prompt_accepted"] != false {
		t.Errorf("trust_prompt_accepted = %v, want false when the watcher is disabled", obj["trust_prompt_accepted"])
	}
	// trust_prompt_wait = 0 means the watcher never captures the pane at all.
	if n := countWithPrefix(ft.Lines(t), "capture-pane"); n != 0 {
		t.Errorf("capture-pane count = %d, want 0 when trust_prompt_wait = 0", n)
	}
	if strings.Contains(stderr, "accepted claude folder-trust prompt") {
		t.Errorf("stderr = %q, must not accept when disabled", stderr)
	}
}

// TestOpenClaudeIgnoresLaunchLineEcho is the dedicated regression guard for the
// live-observed bug: the shell echoes grove's launch line (kickoff text and
// all) the instant grove types it, before Claude boots. The watcher must NOT
// mistake that echo for a running Claude and bail -- it must keep polling until
// the trust prompt appears, then accept it. Bite: restoring the old bare-kickoff
// ready check makes this fail exactly as observed (early exit, no keys,
// trust_prompt_accepted=false, prompt left on screen).
func TestOpenClaudeIgnoresLaunchLineEcho(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Frame 0: ONLY the launch-line echo (full kickoff, no trust/ready markers).
	// Frame 1: the trust prompt finally appears.
	ft.SetPaneFrames(t,
		launchEchoFrame(),
		trustPromptFrame(),
	)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["trust_prompt_accepted"] != true {
		t.Errorf("trust_prompt_accepted = %v, want true (the launch echo must not short-circuit the watch)", obj["trust_prompt_accepted"])
	}
	if !strings.Contains(stderr, "accepted claude folder-trust prompt") {
		t.Errorf("stderr = %q, want the trust prompt to have been accepted", stderr)
	}
	target := "=proj-myrepo-agent:=claude"
	if n := enterSends(ft.Lines(t), target); n != 2 {
		t.Errorf("Enter sends to %s = %d, want 2 (launch + one trust accept)", target, n)
	}
	// It must have polled at least twice: the echo frame, then the trust frame.
	if n := countWithPrefix(ft.Lines(t), "capture-pane"); n < 2 {
		t.Errorf("capture-pane count = %d, want >= 2 (watcher must not exit on the launch echo)", n)
	}
}

// TestOpenClaudeTrustWinsOverReadyMarker verifies trust is checked before
// readiness: a single frame that contains BOTH the trust marker and a ready
// chrome marker must be treated as a trust prompt and accepted.
func TestOpenClaudeTrustWinsOverReadyMarker(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// After the launch echo, a frame carrying the trust marker AND ready chrome.
	ft.SetPaneFrames(t,
		launchEchoFrame(),
		"Do you trust the files in this folder?\n  \xe2\x9d\xaf 1. Yes, I trust this folder\n  esc to interrupt\n",
	)

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "agent", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new --open-claude error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["trust_prompt_accepted"] != true {
		t.Errorf("trust_prompt_accepted = %v, want true (trust must win over a co-present ready marker)", obj["trust_prompt_accepted"])
	}
	if !strings.Contains(stderr, "accepted claude folder-trust prompt") {
		t.Errorf("stderr = %q, want the trust prompt to have been accepted", stderr)
	}
	target := "=proj-myrepo-agent:=claude"
	if n := enterSends(ft.Lines(t), target); n != 2 {
		t.Errorf("Enter sends to %s = %d, want 2 (launch + trust accept, not a ready-exit)", target, n)
	}
}

// ---------------------------------------------------------------------------
// grove worktree --rm (slice B)
// ---------------------------------------------------------------------------

func TestWorktreeRemoveCleanFullTeardown(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Create a worktree with a live tmux session.
	if _, _, err := runCLI(t, []string{"worktree", "--new", "cleanup", "--tmux"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "repo-cleanup")
	assertIsDir(t, wt)
	session := "proj-repo-cleanup"
	if !containsLine(ft.Sessions(t), session) {
		t.Fatalf("session %q not live before --rm; sessions=%v", session, ft.Sessions(t))
	}

	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "cleanup", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --rm error = %v (stderr=%s)", err, stderr)
	}

	obj := decodeJSONObject(t, stdout)
	wantKeys := []string{"path", "removed", "session_killed", "branch_deleted"}
	if len(obj) != len(wantKeys) {
		t.Fatalf("object = %v, want exactly the keys %v", obj, wantKeys)
	}
	if obj["path"] != wt {
		t.Errorf("path = %v, want %q", obj["path"], wt)
	}
	if obj["removed"] != true {
		t.Errorf("removed = %v, want true", obj["removed"])
	}
	if obj["session_killed"] != true {
		t.Errorf("session_killed = %v, want true", obj["session_killed"])
	}
	if obj["branch_deleted"] != true {
		t.Errorf("branch_deleted = %v, want true (branch is merged)", obj["branch_deleted"])
	}

	// The worktree dir is gone, the exact session was killed, the branch deleted.
	assertMissing(t, wt)
	if !containsLine(ft.Lines(t), "kill-session -t ="+session) {
		t.Errorf("tmux invocations = %v, want an exact-match kill-session for %q", ft.Lines(t), session)
	}
	if containsLine(ft.Sessions(t), session) {
		t.Errorf("session %q still live after --rm", session)
	}
	if ok, _ := branchExists(t, repo, "sifatul/cleanup"); ok {
		t.Error("branch sifatul/cleanup should be deleted after --rm")
	}
}

func TestWorktreeRemoveStdoutIsExactlyThePath(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "cleanup"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "repo-cleanup")

	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "cleanup"})
	if err != nil {
		t.Fatalf("grove worktree --rm error = %v", err)
	}
	if got := strings.TrimSpace(stdout); got != wt {
		t.Errorf("stdout = %q, want exactly the removed path %q", stdout, wt)
	}
	if strings.Contains(stdout, "removed") || strings.Contains(stdout, "deleted") {
		t.Errorf("stdout = %q, want no log text on stdout", stdout)
	}
	if !strings.Contains(stderr, "removed worktree at "+wt) {
		t.Errorf("stderr = %q, want the removal logged on stderr", stderr)
	}
}

func TestWorktreeRemoveDirtyRefusedWithoutForce(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "dirty"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "myrepo-dirty")
	// Modify a TRACKED file so git's worktree remove refuses without --force.
	if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("locally changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := runCLI(t, []string{"worktree", "--rm", "dirty"})
	if err == nil {
		t.Fatal("grove worktree --rm error = nil, want a refusal for a dirty worktree without --force")
	}
	assertIsDir(t, wt) // still present after the refusal

	// With --force the removal succeeds.
	if _, _, err := runCLI(t, []string{"worktree", "--rm", "dirty", "--force"}); err != nil {
		t.Fatalf("grove worktree --rm --force error = %v, want success", err)
	}
	assertMissing(t, wt)
}

func TestWorktreeRemoveUnmergedBranchKeptWithoutForce(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "feature"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "repo-feature")
	// Make a commit on the worktree's branch so it is unmerged relative to main,
	// while leaving the working tree clean (so worktree remove itself succeeds).
	if err := os.WriteFile(filepath.Join(wt, "feature.txt"), []byte("work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, wt, "add", "feature.txt")
	testutil.RunGit(t, wt, "commit", "-q", "-m", "feature work")

	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "feature", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --rm error = %v, want success even when the branch is kept (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["removed"] != true {
		t.Errorf("removed = %v, want true", obj["removed"])
	}
	if obj["branch_deleted"] != false {
		t.Errorf("branch_deleted = %v, want false (unmerged branch kept without --force)", obj["branch_deleted"])
	}
	assertMissing(t, wt)
	if ok, _ := branchExists(t, repo, "sifatul/feature"); !ok {
		t.Error("unmerged branch sifatul/feature should survive --rm without --force")
	}
	if !strings.Contains(stderr, "branch sifatul/feature kept") {
		t.Errorf("stderr = %q, want it to say the branch was kept", stderr)
	}
}

func TestWorktreeRemoveForceDeletesUnmergedBranch(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "feature"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "myrepo-feature")
	if err := os.WriteFile(filepath.Join(wt, "feature.txt"), []byte("work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, wt, "add", "feature.txt")
	testutil.RunGit(t, wt, "commit", "-q", "-m", "feature work")

	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "feature", "--force", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --rm --force error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["branch_deleted"] != true {
		t.Errorf("branch_deleted = %v, want true (-D under --force deletes an unmerged branch)", obj["branch_deleted"])
	}
	if ok, _ := branchExists(t, repo, "sifatul/feature"); ok {
		t.Error("branch sifatul/feature should be force-deleted with --rm --force")
	}
}

func TestWorktreeRemoveUnregisteredDirErrors(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	// Never created -- so the resolved dir is not a registered worktree.
	_, _, err := runCLI(t, []string{"worktree", "--rm", "never-made"})
	if err == nil {
		t.Fatal("grove worktree --rm error = nil, want an error for an unregistered worktree")
	}
	if !strings.Contains(err.Error(), "no grove-managed worktree") {
		t.Errorf("error = %v, want it to say the dir is not a registered worktree", err)
	}
}

func TestWorktreeRemoveTmuxAbsentStillRemoves(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	t.Chdir(repo)

	// Create without tmux, then remove with tmux absent from PATH entirely.
	if _, _, err := runCLI(t, []string{"worktree", "--new", "cleanup"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "repo-cleanup")

	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "cleanup", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --rm error = %v, want success when tmux is absent (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["removed"] != true {
		t.Errorf("removed = %v, want true", obj["removed"])
	}
	if obj["session_killed"] != false {
		t.Errorf("session_killed = %v, want false when tmux is absent", obj["session_killed"])
	}
	assertMissing(t, wt)
}

func TestWorktreeRemoveMutualExclusion(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--rm", "x", "--new", "y"}); err == nil {
		t.Error("grove worktree --rm --new error = nil, want a mutual-exclusion error")
	}
	if _, _, err := runCLI(t, []string{"worktree", "--rm", "x", "--list"}); err == nil {
		t.Error("grove worktree --rm --list error = nil, want a mutual-exclusion error")
	}
}

// TestWorktreeRemoveDeletesActualNotConventionBranch guards LOW-2: --rm must
// delete the branch the worktree is ACTUALLY on (from git's record), not the
// convention name branch_prefix+title, in case the user re-branched it.
func TestWorktreeRemoveDeletesActualNotConventionBranch(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "feature"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "repo-feature")
	// Rename the worktree's branch away from the convention name, and add a
	// commit so it is unmerged (exercising -D under --force on the ACTUAL branch).
	testutil.RunGit(t, wt, "branch", "-m", "sifatul/renamed")
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, wt, "add", "f.txt")
	testutil.RunGit(t, wt, "commit", "-q", "-m", "work")

	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "feature", "--force", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --rm --force error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["branch_deleted"] != true {
		t.Errorf("branch_deleted = %v, want true (the ACTUAL branch sifatul/renamed is deleted)", obj["branch_deleted"])
	}
	if ok, _ := branchExists(t, repo, "sifatul/renamed"); ok {
		t.Error("sifatul/renamed (the actual branch) should have been deleted")
	}
	// The convention branch never existed after the rename; nothing spurious.
	if ok, _ := branchExists(t, repo, "sifatul/feature"); ok {
		t.Error("sifatul/feature should not exist (it was renamed away)")
	}
}

// ---------------------------------------------------------------------------
// tmux exact-match target regressions (High-severity: prefix collisions)
// ---------------------------------------------------------------------------

// TestRemoveDoesNotKillPrefixCollidingSession is scenario (a): removing "fix"
// (which has no session) while "fix-auth" has a live session must leave that
// unrelated session untouched.
func TestRemoveDoesNotKillPrefixCollidingSession(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth", "--tmux"}); err != nil {
		t.Fatalf("create fix-auth error = %v", err)
	}
	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix"}); err != nil { // no --tmux: no session for fix
		t.Fatalf("create fix error = %v", err)
	}
	if !containsLine(ft.Sessions(t), "proj-repo-fix-auth") {
		t.Fatalf("precondition: proj-repo-fix-auth should be live; sessions=%v", ft.Sessions(t))
	}

	stdout, stderr, err := runCLI(t, []string{"worktree", "--rm", "fix", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --rm fix error = %v (stderr=%s)", err, stderr)
	}
	if obj := decodeJSONObject(t, stdout); obj["session_killed"] != false {
		t.Errorf("session_killed = %v, want false (fix has no session; the prefix-colliding fix-auth must not be killed)", obj["session_killed"])
	}
	// The unrelated session SURVIVES, and no kill-session was ever issued.
	if !containsLine(ft.Sessions(t), "proj-repo-fix-auth") {
		t.Error("proj-repo-fix-auth was killed by --rm fix: exact-match kill must not touch a prefix-colliding session")
	}
	if n := countWithPrefix(ft.Lines(t), "kill-session"); n != 0 {
		t.Errorf("kill-session invocations = %d, want 0 (no exact session named proj-repo-fix)", n)
	}
	if !strings.Contains(stderr, "no tmux session proj-repo-fix to kill") {
		t.Errorf("stderr = %q, want an honest 'no session to kill' notice", stderr)
	}
}

// TestOpenClaudeCreatesOwnSessionDespitePrefixCollision is scenario (b):
// --new fix --open-claude with fix-auth live must create fix's OWN session and
// never type the kickoff into fix-auth's window.
func TestOpenClaudeCreatesOwnSessionDespitePrefixCollision(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth", "--tmux"}); err != nil {
		t.Fatalf("create fix-auth error = %v", err)
	}

	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "fix", "--open-claude", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --new fix --open-claude error = %v (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["session"] != "proj-repo-fix" {
		t.Errorf("session = %v, want proj-repo-fix", obj["session"])
	}
	if obj["session_created"] != true {
		t.Errorf("session_created = %v, want true (fix must get its OWN session, not reuse fix-auth via prefix match)", obj["session_created"])
	}
	if obj["claude_launched"] != true {
		t.Errorf("claude_launched = %v, want true", obj["claude_launched"])
	}
	if !containsLine(ft.Sessions(t), "proj-repo-fix") {
		t.Errorf("proj-repo-fix should be live; sessions=%v", ft.Sessions(t))
	}
	// No tmux command may ever target the unrelated fix-auth session.
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "send-keys") && strings.Contains(line, "proj-repo-fix-auth") {
			t.Errorf("kickoff typed into the wrong session: %q", line)
		}
	}
}

// TestListStatusIsPerExactSession is scenario (c): a title whose exact session
// is absent shows "-" even when a prefix-colliding session is live.
func TestListStatusIsPerExactSession(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth", "--tmux"}); err != nil {
		t.Fatalf("create fix-auth error = %v", err)
	}
	if _, _, err := runCLI(t, []string{"worktree", "--new", "fix"}); err != nil { // no session
		t.Fatalf("create fix error = %v", err)
	}

	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}
	rows := map[string][]string{}
	for _, line := range strings.Split(strings.TrimRight(stdout, "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 5 {
			rows[f[0]] = f
		}
	}
	if got, ok := rows["fix"]; !ok || got[3] != "-" || got[4] != "-" {
		t.Errorf("fix row = %v, want session/claude columns both %q (no exact proj-repo-fix session)", rows["fix"], "-")
	}
	if got, ok := rows["fix-auth"]; !ok || got[3] != "proj-repo-fix-auth" || got[4] != "idle" {
		t.Errorf("fix-auth row = %v, want session proj-repo-fix-auth and idle", rows["fix-auth"])
	}
}

// ---------------------------------------------------------------------------
// grove worktree --list: session/claude columns (slice C)
// ---------------------------------------------------------------------------

func TestWorktreeListLiveSessionIdle(t *testing.T) {
	_, repo := fixtureRepo(t)
	testutil.NewFakeTmux(t) // default pane command "zsh" -> idle
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "agent", "--tmux"}); err != nil {
		t.Fatalf("create error = %v", err)
	}

	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "myrepo-agent")
	want := "agent\tsifatul/agent\t" + wt + "\tproj-myrepo-agent\tidle"
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("list row = %q, want %q", got, want)
	}

	// JSON view of the same state.
	stdoutJSON, _, err := runCLI(t, []string{"worktree", "--list", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --list --json error = %v", err)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdoutJSON), &entries); err != nil {
		t.Fatalf("stdout = %q not valid JSON: %v", stdoutJSON, err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %v, want 1", entries)
	}
	e := entries[0]
	if e["session"] != "proj-myrepo-agent" {
		t.Errorf("session = %v, want proj-myrepo-agent", e["session"])
	}
	if e["session_active"] != true {
		t.Errorf("session_active = %v, want true", e["session_active"])
	}
	if e["claude_running"] != false {
		t.Errorf("claude_running = %v, want false for an idle pane", e["claude_running"])
	}
}

func TestWorktreeListLiveSessionBusy(t *testing.T) {
	_, repo := fixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "agent", "--tmux"}); err != nil {
		t.Fatalf("create error = %v", err)
	}
	// The claude window's pane is running a non-shell command.
	ft.SetPaneCommand(t, "node")

	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "myrepo-agent")
	want := "agent\tsifatul/agent\t" + wt + "\tproj-myrepo-agent\tbusy"
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("list row = %q, want %q (busy)", got, want)
	}

	stdoutJSON, _, err := runCLI(t, []string{"worktree", "--list", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --list --json error = %v", err)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdoutJSON), &entries); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if entries[0]["claude_running"] != true {
		t.Errorf("claude_running = %v, want true for a busy pane", entries[0]["claude_running"])
	}
}

func TestWorktreeListTmuxAbsent(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	if _, _, err := runCLI(t, []string{"worktree", "--new", "agent"}); err != nil {
		t.Fatalf("create error = %v", err)
	}

	// tmux entirely absent: columns are "-"/null and the command still works.
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	stdout, _, err := runCLI(t, []string{"worktree", "--list"})
	if err != nil {
		t.Fatalf("grove worktree --list error = %v", err)
	}
	wt := filepath.Join(repo, ".worktrees", "myrepo-agent")
	want := "agent\tsifatul/agent\t" + wt + "\t-\t-"
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("list row = %q, want %q", got, want)
	}

	stdoutJSON, _, err := runCLI(t, []string{"worktree", "--list", "--json"})
	if err != nil {
		t.Fatalf("grove worktree --list --json error = %v", err)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdoutJSON), &entries); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	e := entries[0]
	if e["session"] != nil {
		t.Errorf("session = %v, want null when tmux is absent", e["session"])
	}
	if e["session_active"] != false {
		t.Errorf("session_active = %v, want false when tmux is absent", e["session_active"])
	}
	if e["claude_running"] != false {
		t.Errorf("claude_running = %v, want false when tmux is absent", e["claude_running"])
	}
}

// ---------------------------------------------------------------------------
// grove worktree: --new/--list mutual exclusion and neither-flag error
// ---------------------------------------------------------------------------

func TestWorktreeNewAndListMutuallyExclusive(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree", "--new", "fix-auth", "--list"})
	if err == nil {
		t.Fatal("grove worktree --new --list error = nil, want a mutual-exclusion error")
	}
	if !strings.Contains(err.Error(), "--new") || !strings.Contains(err.Error(), "--list") {
		t.Errorf("error = %v, want it to mention both --new and --list", err)
	}
}

func TestWorktreeListWithTmuxErrors(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	// --tmux applies only to --new; combining it with --list must be rejected
	// with a clear one-line error (exit 1) rather than silently ignored.
	_, _, err := runCLI(t, []string{"worktree", "--list", "--tmux"})
	if err == nil {
		t.Fatal("grove worktree --list --tmux error = nil, want an error rejecting the combo")
	}
	if !strings.Contains(err.Error(), "--tmux") {
		t.Errorf("error = %v, want it to mention --tmux", err)
	}
}

func TestWorktreeNeitherNewNorListErrors(t *testing.T) {
	_, repo := fixtureRepo(t)
	t.Chdir(repo)

	_, _, err := runCLI(t, []string{"worktree"})
	if err == nil {
		t.Fatal("grove worktree error = nil, want an error when neither --new nor --list is given")
	}
}

// branchExists is a minimal, gitx-independent check used only to verify
// outcomes of the command under test (avoids depending on gitx internals
// from a black-box command-level assertion).
func branchExists(t *testing.T, repo, branch string) (bool, error) {
	t.Helper()
	// `git branch --list <pattern>` always exits 0, even with no matches, so
	// this is safe to call via the ordinary (fail-on-error) helper.
	out := testutil.RunGit(t, repo, "branch", "--list", branch)
	return strings.TrimSpace(out) != "", nil
}
