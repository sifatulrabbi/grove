package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
	"github.com/spf13/cobra"
)

func runPreparationCommand(t *testing.T, command *cobra.Command, args []string) (stdout, stderr string, runErr error) {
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
	var outBuf, errBuf bytes.Buffer
	outDone, errDone := make(chan struct{}), make(chan struct{})
	go func() { _, _ = io.Copy(&outBuf, outR); close(outDone) }()
	go func() { _, _ = io.Copy(&errBuf, errR); close(errDone) }()
	command.SetArgs(args)
	runErr = command.Execute()
	os.Stdout, os.Stderr = oldStdout, oldStderr
	_ = outW.Close()
	_ = errW.Close()
	<-outDone
	<-errDone
	return outBuf.String(), errBuf.String(), runErr
}

func TestPreparedNewRunsBuiltinTemplateAndNeverLaunchesAgent(t *testing.T) {
	home := fakeHome(t)
	ft := testutil.NewFakeTmux(t)
	record := filepath.Join(t.TempDir(), "bun-record")
	installCommandShim(t, "bun", "printf 'cwd=%s args=%s\\n' \"$PWD\" \"$*\" > \"$BUN_RECORD\"")
	t.Setenv("BUN_RECORD", record)

	stdout, stderr, err := runPreparationCommand(t, newNewCmd(), []string{
		"dashboard", "at", "personal", "with", "ts", "to", "build the dashboard", "--json",
	})
	if err != nil {
		t.Fatalf("prepared new error = %v (stderr=%s)", err, stderr)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("stdout = %q: %v", stdout, err)
	}
	target := filepath.Join(home, "projects", "dashboard")
	if result["path"] != target || result["profile"] != "personal" || result["template"] != "ts" {
		t.Fatalf("result = %#v, want prepared personal ts project at %s", result, target)
	}
	if result["steps_run"] != float64(1) || result["handoff_seeded"] != true {
		t.Fatalf("result = %#v, want one scaffold step and a handoff", result)
	}
	if result["session"] != "proj-dashboard" || result["session_created"] != true {
		t.Fatalf("result = %#v, want prepared project session", result)
	}
	if got, err := os.ReadFile(record); err != nil || string(got) != "cwd="+target+" args=init -y\n" {
		t.Fatalf("bun record = %q, %v", got, err)
	}
	readFileContaining(t, filepath.Join(target, ".planning", "HANDOFF.md"), "build the dashboard")
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "send-keys ") {
			t.Fatalf("built-in template unexpectedly launched or typed into a window: %q", line)
		}
	}
}

func TestBareNewRequiresExplicitProfile(t *testing.T) {
	fakeHome(t)
	stdout, _, err := runPreparationCommand(t, newNewCmd(), []string{"defaulted"})
	if err == nil || !strings.Contains(err.Error(), `"at PROFILE" is required`) {
		t.Fatalf("bare new stdout = %q, error = %v", stdout, err)
	}
}

func TestPreparedNewStartsOptInTemplateWindowCommandSafely(t *testing.T) {
	home := fakeHome(t)
	writeConfig(t, home, `
[templates.web]
steps = []

[templates.web.windows]
server = ["bun", "run", "dev server", "--cwd", "{path}"]
`)
	ft := testutil.NewFakeTmux(t)
	stdout, stderr, err := runPreparationCommand(t, newNewCmd(), []string{"webapp", "at", "personal", "with", "web", "--json"})
	if err != nil {
		t.Fatalf("prepared new error = %v (stderr=%s)", err, stderr)
	}
	var result preparedNewResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.WindowsStarted) != 1 || result.WindowsStarted[0] != "server" {
		t.Fatalf("windows_started = %v, want [server]", result.WindowsStarted)
	}
	target := "=proj-webapp:=server"
	wantLine := "send-keys -t " + target + " -l -- 'bun' 'run' 'dev server' '--cwd' '" + filepath.Join(home, "projects", "webapp") + "'"
	if !containsLine(ft.Lines(t), wantLine) || !containsLine(ft.Lines(t), "send-keys -t "+target+" Enter") {
		t.Fatalf("tmux lines = %v, want literal quoted template command and separate Enter", ft.Lines(t))
	}
}

func TestWorkPreparesAgentNeutralWorkspace(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)
	stdout, stderr, err := runPreparationCommand(t, newWorkCmd(), []string{"on", "fix-auth", "to", "fix redirect", "--json"})
	if err != nil {
		t.Fatalf("work error = %v (stderr=%s)", err, stderr)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"claude_launched", "trust_prompt_accepted", "agent"} {
		if _, present := result[forbidden]; present {
			t.Fatalf("agent-neutral work JSON contains %q: %#v", forbidden, result)
		}
	}
	if result["session"] != "proj-repo-fix-auth" || result["handoff_seeded"] != true {
		t.Fatalf("result = %#v, want session and handoff", result)
	}
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "send-keys ") {
			t.Fatalf("work must never launch an agent; got %q", line)
		}
	}
}

func TestFinishRefusesBusyAgentBeforeForce(t *testing.T) {
	home, repo := cleanFixtureRepo(t)
	writeConfig(t, home, `
[defaults]
tmux_windows = ["shell", "agent-codex"]
`)
	ft := testutil.NewFakeTmux(t)
	t.Chdir(repo)
	if _, stderr, err := runPreparationCommand(t, newWorkCmd(), []string{"on", "review"}); err != nil {
		t.Fatalf("work error = %v (stderr=%s)", err, stderr)
	}
	ft.SetPaneCommand(t, "codex")
	if _, _, err := runPreparationCommand(t, newFinishCmd(), []string{"review"}); err == nil || !strings.Contains(err.Error(), "agent-codex") {
		t.Fatalf("finish error = %v, want busy agent refusal", err)
	}
	worktree := filepath.Join(repo, ".worktrees", "repo-review")
	assertIsDir(t, worktree)
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "kill-session ") {
			t.Fatalf("finish killed a session before busy-agent refusal: %q", line)
		}
	}

	stdout, stderr, err := runPreparationCommand(t, newFinishCmd(), []string{"review", "--force", "--json"})
	if err != nil {
		t.Fatalf("finish --force error = %v (stderr=%s)", err, stderr)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(stdout), &result); err != nil || result["removed"] != true {
		t.Fatalf("finish JSON = %q, %v", stdout, err)
	}
	if !containsLine(ft.Lines(t), "kill-session -t =proj-repo-review") {
		t.Fatalf("tmux lines = %v, want exact session kill", ft.Lines(t))
	}
	for _, line := range ft.Lines(t) {
		if strings.Contains(line, "kill-server") {
			t.Fatalf("forbidden broad cleanup: %q", line)
		}
	}
}

func installCommandShim(t *testing.T, name, body string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nset -eu\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func readFileContaining(t *testing.T, path, substring string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), substring) {
		t.Fatalf("%s = %q, want it to contain %q", path, b, substring)
	}
	return string(b)
}
