package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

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

	stdout, stderr, err := runCLI(t, []string{"new", "myapp"})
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

	stdout, stderr, err := runCLI(t, []string{"new", "cleanpath"})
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

	_, _, err := runCLI(t, []string{"new", "myapp"})
	if err == nil {
		t.Fatal("grove new error = nil, want error for an existing non-empty target")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("error = %v, want it to mention already existing", err)
	}
}

func TestNewExistingEmptyTargetSucceeds(t *testing.T) {
	home := fakeHome(t)
	target := filepath.Join(home, "projects", "myapp")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := runCLI(t, []string{"new", "myapp"})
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

func TestWorktreeNewFullFlow(t *testing.T) {
	home, repo := fixtureRepo(t)
	_ = home

	t.Chdir(repo)
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "fix-auth"})
	if err != nil {
		t.Fatalf("grove worktree --new error = %v (stderr=%s)", err, stderr)
	}

	wt := filepath.Join(repo, ".worktrees", "fix-auth")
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
	wt := filepath.Join(repo, ".worktrees", "idempotent")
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
	want := filepath.Join(repo, ".worktrees", "from-nested")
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

	wt := filepath.Join(repo, ".worktrees", "feature")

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

	wt := filepath.Join(repo, ".worktrees", "pre-existing")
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

	wt := filepath.Join(repo, ".worktrees", "tmuxy")
	stdout, stderr, err := runCLI(t, []string{"worktree", "--new", "tmuxy", "--tmux"})
	if err != nil {
		t.Fatalf("grove worktree --new --tmux error = %v (stderr=%s)", err, stderr)
	}

	wantSession := "proj-myrepo-tmuxy"
	wantLines := []string{
		"has-session -t " + wantSession, // setupTmux always probes before creating
		"new-session -d -s " + wantSession + " -n edit -c " + wt,
		"new-window -t " + wantSession + " -n shell -c " + wt,
		"new-window -t " + wantSession + " -n server -c " + wt,
		"new-window -t " + wantSession + " -n claude -c " + wt,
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

	wt := filepath.Join(repo, ".worktrees", "notmux")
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
