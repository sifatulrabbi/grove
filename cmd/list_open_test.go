package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/fleet"
	"github.com/sifatulrabbi/grove/internal/testutil"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/spf13/cobra"
)

func runListOpenCommand(t *testing.T, command *cobra.Command, args []string) (string, string, error) {
	t.Helper()
	oldStdout, oldStderr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW
	var stdout, stderr bytes.Buffer
	outDone, errDone := make(chan struct{}), make(chan struct{})
	go func() { _, _ = io.Copy(&stdout, outR); close(outDone) }()
	go func() { _, _ = io.Copy(&stderr, errR); close(errDone) }()
	command.SetArgs(args)
	runErr := command.Execute()
	os.Stdout, os.Stderr = oldStdout, oldStderr
	_ = outW.Close()
	_ = errW.Close()
	<-outDone
	<-errDone
	return stdout.String(), stderr.String(), runErr
}

func TestListJSONUsesGlobalDiscoveryByDefault(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	other := filepath.Join(home, "projects", "web")
	testutil.InitGitRepo(t, repo)
	testutil.InitGitRepo(t, other)
	t.Chdir(repo)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	stdout, _, err := runListOpenCommand(t, newListCmd(), []string{"--json"})
	if err != nil {
		t.Fatal(err)
	}
	var rows []fleet.Row
	if err := json.Unmarshal([]byte(stdout), &rows); err != nil {
		t.Fatalf("list JSON %q: %v", stdout, err)
	}
	if len(rows) != 2 || rows[0].Repo != "api" || rows[1].Repo != "web" || rows[0].Session != nil || rows[0].Agents == nil {
		t.Fatalf("rows = %+v, want global inactive api and web projects", rows)
	}
}

func TestListPlainOutputUsesVerticalBlocks(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	worktree := filepath.Join(repo, ".worktrees", "api-fix-auth")
	testutil.RunGit(t, repo, "worktree", "add", "-q", "-b", "task/fix-auth", worktree)
	t.Chdir(repo)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	stdout, _, err := runListOpenCommand(t, newListCmd(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "Project: api\n" +
		"  Profile: personal\n" +
		"  Path: " + repo + "\n" +
		"  Session: -\n" +
		"  Agents: -\n\n" +
		"Worktree: api / fix-auth\n" +
		"  Profile: personal\n" +
		"  Branch: task/fix-auth\n" +
		"  Path: " + worktree + "\n" +
		"  Session: -\n" +
		"  Agents: -\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestRootRegistersListWithoutStatusAlias(t *testing.T) {
	commands := make(map[string]bool)
	for _, command := range newRootCmd().Commands() {
		commands[command.Name()] = true
	}
	if !commands["list"] || commands["status"] {
		t.Fatalf("commands = %v, want list and no status alias", commands)
	}
}

func TestListCurrentFromManagedWorktreeScopesRepository(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	other := filepath.Join(home, "projects", "web")
	testutil.InitGitRepo(t, repo)
	testutil.InitGitRepo(t, other)
	worktree := filepath.Join(repo, ".worktrees", "api-fix-auth")
	testutil.RunGit(t, repo, "worktree", "add", "-q", "-b", "task/fix-auth", worktree)
	subdir := filepath.Join(worktree, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(subdir)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	stdout, _, err := runListOpenCommand(t, newListCmd(), []string{"--current", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	var rows []fleet.Row
	if err := json.Unmarshal([]byte(stdout), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Path != repo || rows[1].Path != worktree {
		t.Fatalf("rows = %+v, want only api project and managed worktree", rows)
	}
}

func TestListCurrentOutsideGitReturnsClearError(t *testing.T) {
	fakeHome(t)
	t.Chdir(t.TempDir())
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	_, _, err := runListOpenCommand(t, newListCmd(), []string{"--current"})
	if err == nil || !strings.Contains(err.Error(), "requires being inside a Git repository") {
		t.Fatalf("error = %v, want clear outside-Git error", err)
	}
}

func TestListEmptyOutputIsSensible(t *testing.T) {
	fakeHome(t)
	t.Chdir(t.TempDir())
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	stdout, _, err := runListOpenCommand(t, newListCmd(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "No projects or worktrees found.\n" {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestOpenCreatesMissingSessionThenAttachesExactly(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	fake := testutil.NewFakeTmux(t)
	t.Setenv("TMUX", "")

	_, stderr, err := runListOpenCommand(t, newOpenCmd(), []string{"api"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "opening tmux session proj-api") {
		t.Errorf("stderr = %q", stderr)
	}
	lines := fake.Lines(t)
	for _, want := range []string{
		"list-sessions -F #{session_name}",
		"has-session -t =proj-api",
		"new-session -d -s proj-api -n edit -c " + repo,
		"attach -t =proj-api",
	} {
		if !containsLine(lines, want) {
			t.Errorf("tmux calls missing %q: %v", want, lines)
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "kill-") {
			t.Errorf("open emitted destructive tmux command %q", line)
		}
	}
}

func TestOpenInsideTmuxSwitchesExactExistingSession(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	fake := testutil.NewFakeTmux(t)
	if err := os.WriteFile(fake.StatePath, []byte("proj-api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUX", "/tmp/fake-client")

	_, _, err := runListOpenCommand(t, newOpenCmd(), []string{"api"})
	if err != nil {
		t.Fatal(err)
	}
	lines := fake.Lines(t)
	if !containsLine(lines, "switch-client -t =proj-api") {
		t.Errorf("tmux calls = %v, want exact switch-client", lines)
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "attach ") || strings.HasPrefix(line, "new-session ") {
			t.Errorf("existing in-tmux open used wrong operation: %q", line)
		}
	}
}

func TestOpenReconcilesExistingPartialSession(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	fake := testutil.NewFakeTmux(t)
	t.Setenv("TMUX", "")
	if err := tmuxx.CreateSession("proj-api", repo, []string{"zsh", "shell"}); err != nil {
		t.Fatal(err)
	}

	_, _, err := runListOpenCommand(t, newOpenCmd(), []string{"api"})
	if err != nil {
		t.Fatal(err)
	}
	windows, err := tmuxx.ListWindows("proj-api")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(windows, ","); got != "zsh,shell,edit,server" {
		t.Fatalf("windows = %q, want partial session reconciled", got)
	}
	for _, line := range fake.Lines(t) {
		if strings.HasPrefix(line, "kill-") {
			t.Fatalf("open emitted destructive tmux command %q", line)
		}
	}
}

func TestOpenGrammarRejectsExtraWords(t *testing.T) {
	_, _, err := runListOpenCommand(t, newOpenCmd(), []string{"api", "at", "work", "extra"})
	if err == nil || !strings.Contains(err.Error(), "unexpected \"extra\"") {
		t.Fatalf("error = %v", err)
	}
}
