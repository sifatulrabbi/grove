package agent

import (
	"bytes"
	"os"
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
	// The fake reports one pane command globally; same-agent busy refusal is
	// covered above, while this case proves a distinct window is selected.
	state.SetPaneCommand(t, "zsh")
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

func TestBuildLaunchLineDoesNotInterpretAgentName(t *testing.T) {
	line := buildLaunchLine("codex", "hello")
	if !strings.Contains(line, "command -v codex") || !strings.Contains(line, "codex 'hello'") {
		t.Fatalf("line = %q", line)
	}
}

func clearFakeLog(t *testing.T, fake *testutil.FakeTmux) {
	t.Helper()
	if err := os.WriteFile(fake.LogPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
