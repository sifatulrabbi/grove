package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// This file covers a behaviour that cannot be exercised safely in-process
// (see cmd_test.go for the bulk of the command-layer tests, which run
// in-process for coverage attribution):
//
//   - Execute()'s os.Exit(1) wrapper -- calling this in-process would
//     terminate the test binary itself.
//
// This requires exec'ing the actual compiled grove binary rather than
// calling into the package in-process, so (unlike cmd_test.go) it does not
// contribute to this package's `go test -cover` percentage; it exists for
// end-to-end confidence in the real binary, per the project's own stated
// verification approach (build the binary; run it for real).

var (
	e2eBinOnce sync.Once
	e2eBinPath string
	e2eBinErr  error
)

// TestMain builds the real binary lazily (see e2eBinary) and, once every
// test in the package has run, removes the build artifact so .tmp/ ends up
// clean apart from .gitkeep.
func TestMain(m *testing.M) {
	code := m.Run()
	os.RemoveAll(filepath.Join("..", ".tmp", "e2e-bin"))
	os.Exit(code)
}

// e2eBinary builds ./... into .tmp/e2e-bin/grove once (shared across every
// test in this file) and returns its path.
func e2eBinary(t *testing.T) string {
	t.Helper()
	e2eBinOnce.Do(func() {
		root := testutil.RepoRoot(t)
		dir := filepath.Join(root, ".tmp", "e2e-bin")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			e2eBinErr = err
			return
		}
		bin := filepath.Join(dir, "grove")
		build := exec.Command("go", "build", "-o", bin, ".")
		build.Dir = root
		var out bytes.Buffer
		build.Stdout = &out
		build.Stderr = &out
		if err := build.Run(); err != nil {
			e2eBinErr = fmt.Errorf("go build: %v\n%s", err, out.String())
			return
		}
		e2eBinPath = bin
	})
	if e2eBinErr != nil {
		t.Fatalf("building grove binary: %v", e2eBinErr)
	}
	return e2eBinPath
}

// overrideEnv returns a copy of base with any existing entries for the keys
// in kv removed, then kv appended. Plain append(os.Environ(), "HOME=x")
// would leave an earlier "HOME=<real>" entry in place too, and precedence
// between duplicate keys in an exec environment is not guaranteed across
// platforms, so overriding this way is the safe option.
func overrideEnv(base []string, kv ...string) []string {
	remove := make(map[string]bool, len(kv))
	for _, e := range kv {
		if i := strings.IndexByte(e, '='); i >= 0 {
			remove[e[:i]] = true
		}
	}
	out := make([]string, 0, len(base)+len(kv))
	for _, e := range base {
		if i := strings.IndexByte(e, '='); i >= 0 && remove[e[:i]] {
			continue
		}
		out = append(out, e)
	}
	return append(out, kv...)
}

func TestE2EUnknownCommandExitsNonzero(t *testing.T) {
	bin := e2eBinary(t)

	cmd := exec.Command(bin, "bogus-command")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	runErr := cmd.Run()

	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) {
		t.Fatalf("Run() error = %v (%T), want *exec.ExitError", runErr, runErr)
	}
	if exitErr.ExitCode() != 1 {
		t.Errorf("exit code = %d, want 1", exitErr.ExitCode())
	}
	if !strings.HasPrefix(errb.String(), "grove: ") {
		t.Errorf("stderr = %q, want it to start with %q", errb.String(), "grove: ")
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty on error", out.String())
	}
}

func TestE2ENewSucceeds(t *testing.T) {
	bin := e2eBinary(t)
	home := filepath.Join(testutil.ItestDir(t), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "new", "demo")
	cmd.Env = overrideEnv(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
	)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("grove new (subprocess) error = %v\nstderr=%s", err, errb.String())
	}

	want := filepath.Join(home, "projects", "demo")
	if got := strings.TrimSpace(out.String()); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(want, "README.md")); err != nil {
		t.Errorf("README.md missing: %v", err)
	}
	if exitCode := cmd.ProcessState.ExitCode(); exitCode != 0 {
		t.Errorf("exit code = %d, want 0", exitCode)
	}
}

// TestE2ETmuxNeverAttachesAndProcessExits confirms, against the real
// compiled binary (not the in-process test harness), that `worktree --new
// --tmux` prepares the session and then returns normally -- grove no longer
// attaches or switch-clients, so the subprocess must exit on its own rather
// than exec-replacing itself. It uses the fake tmux binary stub so no real
// tmux server is touched.
func TestE2ETmuxNeverAttachesAndProcessExits(t *testing.T) {
	testutil.RequireGit(t)
	bin := e2eBinary(t)

	itest := testutil.ItestDir(t)
	home := filepath.Join(itest, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(itest, "repo")
	testutil.InitGitRepo(t, repo)

	ft := testutil.NewFakeTmux(t)

	cmd := exec.Command(bin, "worktree", "--new", "attach-test", "--tmux")
	cmd.Dir = repo
	cmd.Env = overrideEnv(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"TMUX=",
	)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("grove worktree --new --tmux (subprocess) error = %v\nstderr=%s", err, errb.String())
	}
	if exitCode := cmd.ProcessState.ExitCode(); exitCode != 0 {
		t.Errorf("exit code = %d, want 0", exitCode)
	}

	lines := ft.Lines(t)
	if len(lines) == 0 {
		t.Fatal("no tmux invocations recorded")
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "attach-session") || strings.HasPrefix(line, "switch-client") {
			t.Errorf("unexpected attach call: %q, grove must never attach", line)
		}
	}
	wantSession := "proj-repo-attach-test"
	if !strings.Contains(errb.String(), "tmux session ready: "+wantSession) {
		t.Errorf("stderr = %q, want it to mention the session is ready", errb.String())
	}
}
