package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

func TestLaunchExplicitAgentInExistingProject(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	fake := testutil.NewFakeTmux(t)
	t.Chdir(root)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"codex", "on", "api", "to", "fix the user's $PATH"})
	stdout, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}
	if strings.TrimSpace(stdout) != "proj-api:agent-codex" {
		t.Fatalf("stdout = %q", stdout)
	}
	calls := strings.Join(fake.Lines(t), "\n")
	for _, want := range []string{
		"new-session -d -s proj-api",
		"new-window -t =proj-api -n agent-codex",
		"send-keys -t =proj-api:=agent-codex -l",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("tmux calls missing %q:\n%s", want, calls)
		}
	}
	if !strings.Contains(calls, `'fix the user'\''s $PATH'`) {
		t.Errorf("message not safely quoted:\n%s", calls)
	}
}

func TestLaunchInfersCurrentWorktree(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	worktree := filepath.Join(root, ".worktrees", "api-fix-auth")
	if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, root, "worktree", "add", "-q", "-b", "sifatul/fix-auth", worktree)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	testutil.NewFakeTmux(t)
	t.Chdir(worktree)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"claude-fable", "to", "review this"})
	stdout, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}
	if strings.TrimSpace(stdout) != "proj-api-fix-auth:agent-claude-fable" {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestLaunchWithoutMessageSendsAgentCommandOnly(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	fake := testutil.NewFakeTmux(t)
	t.Chdir(root)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"codex", "on", "api"})
	_, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}
	want := " && codex"
	if got := launchSendKeysLine(t, fake.Lines(t)); !strings.HasSuffix(got, want) {
		t.Errorf("send-keys line = %q, want suffix %q", got, want)
	}
}

func TestLaunchSendsCustomAgentNameDirectlyToInteractiveShell(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	fake := testutil.NewFakeTmux(t)
	t.Chdir(root)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"claude-opus", "on", "api", "to", "triage current work"})
	_, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}

	got := launchSendKeysLine(t, fake.Lines(t))
	want := " && claude-opus 'triage current work'"
	if !strings.HasSuffix(got, want) {
		t.Fatalf("send-keys line = %q, want suffix %q", got, want)
	}
	if strings.Contains(got, "command -v") {
		t.Fatalf("send-keys line unexpectedly preflights the custom command instead of letting the interactive shell resolve it: %q", got)
	}
}

func TestLaunchRejectsBlankExplicitMessage(t *testing.T) {
	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"codex", "to", ""})
	_, _, err := captureCommandIO(t, cmd.Execute)
	if err == nil || !strings.Contains(err.Error(), `"to" MESSAGE must not be blank`) {
		t.Fatalf("error = %v", err)
	}
}

func TestLaunchUsesExplicitCommandWithoutChangingAgentIdentity(t *testing.T) {
	tests := []struct {
		name     string
		agent    string
		command  string
		message  string
		wantLine string
	}{
		{
			name: "OpenCode style", agent: "opencode", command: "opencode run",
			message: "triage the PRs", wantLine: "opencode run 'triage the PRs'",
		},
		{
			name: "arbitrary command with flags", agent: "reviewer", command: "my-agent --mode review",
			message: `review the user's change`, wantLine: `my-agent --mode review 'review the user'\''s change'`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := fakeHome(t)
			root := filepath.Join(home, "projects", "api")
			testutil.InitGitRepo(t, root)
			writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
			fake := testutil.NewFakeTmux(t)
			t.Chdir(root)

			cmd := newLaunchCmd()
			cmd.SetArgs([]string{tt.agent, "with", tt.command, "on", "api", "to", tt.message})
			stdout, stderr, err := captureCommandIO(t, cmd.Execute)
			if err != nil {
				t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
			}
			if strings.TrimSpace(stdout) != "proj-api:agent-"+tt.agent {
				t.Fatalf("stdout = %q", stdout)
			}
			calls := strings.Join(fake.Lines(t), "\n")
			if !strings.Contains(calls, " && "+tt.wantLine) {
				t.Errorf("tmux calls do not contain exact launch line %q:\n%s", tt.wantLine, calls)
			}
		})
	}
}

func TestLaunchCustomCommandWithoutMessageIsSentExactly(t *testing.T) {
	home := fakeHome(t)
	root := filepath.Join(home, "projects", "api")
	testutil.InitGitRepo(t, root)
	writeConfig(t, home, `
default_profile = "personal"
[profiles.personal]
root = "~/projects"
`)
	fake := testutil.NewFakeTmux(t)
	t.Chdir(root)

	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"opencode", "with", "opencode run --resume", "on", "api"})
	_, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("launch error = %v (stderr=%s)", err, stderr)
	}
	if got, want := launchSendKeysLine(t, fake.Lines(t)), " && opencode run --resume"; !strings.HasSuffix(got, want) {
		t.Errorf("send-keys line = %q, want suffix %q", got, want)
	}
}

func launchSendKeysLine(t *testing.T, lines []string) string {
	t.Helper()
	for _, line := range lines {
		if strings.HasPrefix(line, "send-keys ") && strings.Contains(line, " -l ") {
			return line
		}
	}
	t.Fatalf("tmux calls did not include a literal send-keys invocation: %q", lines)
	return ""
}

func TestLaunchRejectsBlankExplicitCommand(t *testing.T) {
	cmd := newLaunchCmd()
	cmd.SetArgs([]string{"opencode", "with", " \t ", "to", "triage"})
	_, _, err := captureCommandIO(t, cmd.Execute)
	if err == nil || !strings.Contains(err.Error(), `"with" COMMAND must not be blank`) {
		t.Fatalf("error = %v", err)
	}
}

func TestLaunchHelpDocumentsCustomCommand(t *testing.T) {
	help := newLaunchCmd().UsageString()
	for _, want := range []string{
		`launch AGENT [with COMMAND] [on TARGET] [at PROFILE] [to "MESSAGE"]`,
		`grove launch opencode with "opencode run" on fix-auth`,
		`grove launch codex on fix-auth to "implement the fix"`,
	} {
		if !strings.Contains(help, want) {
			t.Errorf("launch help missing %q:\n%s", want, help)
		}
	}
}
