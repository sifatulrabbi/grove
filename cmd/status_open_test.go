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

func runStatusOpenCommand(t *testing.T, command *cobra.Command, args []string) (string, string, error) {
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

func TestStatusJSONIncludesInactiveProject(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	stdout, _, err := runStatusOpenCommand(t, newStatusCmd(), []string{"--json"})
	if err != nil {
		t.Fatal(err)
	}
	var rows []fleet.Row
	if err := json.Unmarshal([]byte(stdout), &rows); err != nil {
		t.Fatalf("status JSON %q: %v", stdout, err)
	}
	if len(rows) != 1 || rows[0].Repo != "api" || rows[0].Session != nil || rows[0].Agents == nil {
		t.Fatalf("rows = %+v, want inactive api project with empty agents", rows)
	}
}

func TestStatusPlainOutputIncludesColumnHeaders(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	t.Chdir(repo)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	stdout, _, err := runStatusOpenCommand(t, newStatusCmd(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "PROFILE\tREPOSITORY\tTASK\tBRANCH\tPATH\tSESSION\tAGENTS\n" +
		"personal\tapi\t-\t-\t" + repo + "\t-\t-\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestOpenCreatesMissingSessionThenAttachesExactly(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	repo := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, repo)
	fake := testutil.NewFakeTmux(t)
	t.Setenv("TMUX", "")

	_, stderr, err := runStatusOpenCommand(t, newOpenCmd(), []string{"api"})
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

	_, _, err := runStatusOpenCommand(t, newOpenCmd(), []string{"api"})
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

	_, _, err := runStatusOpenCommand(t, newOpenCmd(), []string{"api"})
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
	_, _, err := runStatusOpenCommand(t, newOpenCmd(), []string{"api", "at", "work", "extra"})
	if err == nil || !strings.Contains(err.Error(), "unexpected \"extra\"") {
		t.Fatalf("error = %v", err)
	}
}
