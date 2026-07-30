package agent

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

func TestValidateName(t *testing.T) {
	for _, name := range []string{"codex", "claude-fable", "agent_2", "gpt.5"} {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", "../codex", "codex --flag", "codex;echo"} {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", name)
		}
	}
}

func TestLaunchCreatesDedicatedWindowAndQuotesMessage(t *testing.T) {
	state := testutil.NewFakeTmux(t)
	if err := tmuxx.CreateSession("proj-api-fix", t.TempDir(), []string{"shell"}); err != nil {
		t.Fatal(err)
	}
	clearFakeLog(t, state)

	var log bytes.Buffer
	result, err := Launch(Options{
		Agent: "codex", Message: `fix the user's $PATH; then explain`,
		Session: "proj-api-fix", WorkingDir: "/tmp/api-fix", Err: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.WindowCreated || !result.Submitted || result.Window != "agent-codex" {
		t.Fatalf("result = %#v", result)
	}
	calls := strings.Join(state.Lines(t), "\n")
	for _, want := range []string{
		"new-window -t =proj-api-fix -n agent-codex -c /tmp/api-fix",
		"display-message -p -t =proj-api-fix:=agent-codex",
		"send-keys -t =proj-api-fix:=agent-codex -l",
		"send-keys -t =proj-api-fix:=agent-codex Enter",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("calls missing %q:\n%s", want, calls)
		}
	}
	if !strings.Contains(calls, `'fix the user'\''s $PATH; then explain'`) {
		t.Errorf("message was not safely single-quoted:\n%s", calls)
	}
	if !strings.Contains(log.String(), "launched codex in proj-api-fix:agent-codex") {
		t.Errorf("log = %q", log.String())
	}
}

func TestLaunchSendsCompleteLongUTF8Message(t *testing.T) {
	state := testutil.NewFakeTmux(t)
	dir := t.TempDir()
	if err := tmuxx.CreateSession("proj-api-fix", dir, []string{"shell"}); err != nil {
		t.Fatal(err)
	}
	clearFakeLog(t, state)
	message := strings.Repeat("review—", 200)

	if _, err := Launch(Options{Agent: "claude", Message: message, Session: "proj-api-fix", WorkingDir: dir}); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}

	const prefix = "send-keys -t =proj-api-fix:=agent-claude -l -- "
	var chunks []string
	for _, call := range state.Lines(t) {
		if strings.HasPrefix(call, prefix) {
			chunks = append(chunks, strings.TrimPrefix(call, prefix))
		}
	}
	want := buildLaunchLine("claude", "", message)
	if len(chunks) < 2 {
		t.Fatalf("literal send-keys calls = %d, want multiple calls for %d-byte launch line", len(chunks), len([]byte(want)))
	}
	if got := strings.Join(chunks, ""); !strings.HasSuffix(got, " && "+want) {
		t.Errorf("reassembled launch line does not contain the complete launch command: got %d bytes, command %d", len([]byte(got)), len([]byte(want)))
	}
}

func TestLaunchDoesNotReportSuccessWithoutAcknowledgement(t *testing.T) {
	state := testutil.NewFakeTmux(t)
	dir := t.TempDir()
	if err := tmuxx.CreateSession("proj-api-fix", dir, []string{"shell"}); err != nil {
		t.Fatal(err)
	}
	state.SuppressAcknowledgement(t)
	clearFakeLog(t, state)

	var log bytes.Buffer
	result, err := Launch(Options{Agent: "claude", Message: "review", Session: "proj-api-fix", WorkingDir: dir, Err: &log})
	if err == nil || !strings.Contains(err.Error(), "not acknowledged") {
		t.Fatalf("Launch() error = %v, want acknowledgement error", err)
	}
	if result.Submitted {
		t.Fatalf("result = %#v, want Submitted false", result)
	}
	if strings.Contains(log.String(), "launched") {
		t.Fatalf("log reported successful launch: %q", log.String())
	}
}

func TestLaunchRefusesBusySameAgentWindow(t *testing.T) {
	state := testutil.NewFakeTmux(t)
	if err := tmuxx.CreateSession("proj-api-fix", t.TempDir(), []string{"agent-codex"}); err != nil {
		t.Fatal(err)
	}
	state.SetPaneCommand(t, "codex")
	clearFakeLog(t, state)

	_, err := Launch(Options{Agent: "codex", Message: "continue", Session: "proj-api-fix", WorkingDir: "/tmp/api-fix"})
	if err == nil || !strings.Contains(err.Error(), "already busy") {
		t.Fatalf("Launch() error = %v, want busy error", err)
	}
	for _, call := range state.Lines(t) {
		if strings.HasPrefix(call, "send-keys ") {
			t.Fatalf("busy launch sent keys: %q", call)
		}
	}
}

func TestLaunchAllowsDifferentAgentWindows(t *testing.T) {
	state := testutil.NewFakeTmux(t)
	dir := t.TempDir()
	if err := tmuxx.CreateSession("proj-api-fix", dir, []string{"agent-codex"}); err != nil {
		t.Fatal(err)
	}
	clearFakeLog(t, state)

	result, err := Launch(Options{Agent: "claude-fable", Message: "review", Session: "proj-api-fix", WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if result.Window != "agent-claude-fable" || !result.WindowCreated {
		t.Fatalf("result = %#v", result)
	}
}

func TestLaunchRequiresExistingSession(t *testing.T) {
	testutil.NewFakeTmux(t)
	_, err := Launch(Options{Agent: "codex", Message: "work", Session: "missing", WorkingDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Launch() error = %v", err)
	}
}

func TestBuildLaunchLine(t *testing.T) {
	tests := []struct {
		name    string
		agent   string
		command string
		message string
		want    string
	}{
		{name: "default style", agent: "codex", message: "hello", want: "codex 'hello'"},
		{name: "default without message", agent: "codex", want: "codex"},
		{name: "OpenCode", agent: "opencode", command: "opencode run", message: "triage the PRs", want: "opencode run 'triage the PRs'"},
		{name: "custom command without message", agent: "opencode", command: "opencode run --resume", want: "opencode run --resume"},
		{name: "arbitrary flags", agent: "reviewer", command: "my-agent --mode review", message: "review this", want: "my-agent --mode review 'review this'"},
		{name: "message quote safety", agent: "opencode", command: "opencode run", message: `review the user's $PATH; echo unsafe`, want: `opencode run 'review the user'\''s $PATH; echo unsafe'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildLaunchLine(tt.agent, tt.command, tt.message); got != tt.want {
				t.Fatalf("buildLaunchLine() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDefaultAgentLaunchUsesInteractiveShellCustomResolution(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh is required for the interactive-shell regression test")
	}
	zdotdir := t.TempDir()
	output := filepath.Join(t.TempDir(), "agent-args")
	zshrc := `command_not_found_handler() {
  if [[ "$1" == "claude-opus" ]]; then
    shift
    printf '%s\n' "$@" > "$GROVE_AGENT_ARGS"
    return 0
  fi
  return 127
}
`
	if err := os.WriteFile(filepath.Join(zdotdir, ".zshrc"), []byte(zshrc), 0o600); err != nil {
		t.Fatal(err)
	}

	message := "triage and prepare me a report on the current work progress, how much we have worked what's being done, what's remaining etc."
	line := buildLaunchLine("claude-opus", "", message)
	command := exec.Command(zsh, "-ic", line)
	command.Env = append(os.Environ(), "ZDOTDIR="+zdotdir, "GROVE_AGENT_ARGS="+output)
	if got, err := command.CombinedOutput(); err != nil {
		t.Fatalf("interactive launch failed: %v\n%s", err, got)
	}
	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("custom agent command was not invoked: %v", err)
	}
	if strings.TrimSpace(string(got)) != message {
		t.Fatalf("custom agent received %q, want exact issue message %q", strings.TrimSpace(string(got)), message)
	}
}

func TestLaunchAllowsMissingMessage(t *testing.T) {
	state := testutil.NewFakeTmux(t)
	dir := t.TempDir()
	if err := tmuxx.CreateSession("proj-api-fix", dir, []string{"shell"}); err != nil {
		t.Fatal(err)
	}
	clearFakeLog(t, state)

	if _, err := Launch(Options{Agent: "opencode", Command: "opencode run --resume", Session: "proj-api-fix", WorkingDir: dir}); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	var got string
	for _, line := range state.Lines(t) {
		if strings.HasPrefix(line, "send-keys ") && strings.Contains(line, " -l ") {
			got = line
			break
		}
	}
	if want := " && opencode run --resume"; !strings.HasSuffix(got, want) {
		t.Errorf("send-keys line = %q, want suffix %q", got, want)
	}
}

func TestLaunchAcknowledgesFastCustomCommand(t *testing.T) {
	for _, command := range []string{":", "quick() { :; }; quick"} {
		t.Run(command, func(t *testing.T) {
			state := testutil.NewFakeTmux(t)
			dir := t.TempDir()
			if err := tmuxx.CreateSession("proj-fast", dir, []string{"shell"}); err != nil {
				t.Fatal(err)
			}
			clearFakeLog(t, state)

			result, err := Launch(Options{Agent: "quick", Command: command, Session: "proj-fast", WorkingDir: dir})
			if err != nil {
				t.Fatalf("Launch() fast command error = %v", err)
			}
			if !result.Submitted {
				t.Fatalf("result = %#v, want Submitted true", result)
			}
		})
	}
}

func TestLaunchRejectsBlankCommand(t *testing.T) {
	_, err := Launch(Options{Agent: "reviewer", Command: " \t ", Message: "review", Session: "unused", WorkingDir: "/tmp"})
	if err == nil || !strings.Contains(err.Error(), "launch command must not be blank") {
		t.Fatalf("Launch() error = %v, want blank command error", err)
	}
}

func clearFakeLog(t *testing.T, fake *testutil.FakeTmux) {
	t.Helper()
	if err := os.WriteFile(fake.LogPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
