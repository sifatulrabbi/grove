package workflow

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

func TestPrepareSessionIsAgentNeutralAndIdempotent(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	var diagnostics bytes.Buffer
	opts := SessionOptions{
		Prefix:     "proj-",
		RepoName:   "grove",
		Title:      "fix-auth",
		WorkingDir: t.TempDir(),
		Windows:    []string{"edit", "shell", "agent"},
		Err:        &diagnostics,
	}

	first, err := PrepareSession(opts)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PrepareSession(opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.Name != "proj-grove-fix-auth" || !first.Created {
		t.Fatalf("first result = %+v, want a newly-created convention-named session", first)
	}
	if second.Name != first.Name || second.Created {
		t.Fatalf("second result = %+v, want the existing session reused", second)
	}
	if len(first.WindowsCreated) != 3 || len(second.WindowsCreated) != 0 {
		t.Fatalf("first windows = %v, second windows = %v; want all then none", first.WindowsCreated, second.WindowsCreated)
	}
	newSessions := 0
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "new-session ") {
			newSessions++
		}
	}
	if newSessions != 1 {
		t.Fatalf("new-session calls = %d, want exactly one", newSessions)
	}
	if !strings.Contains(diagnostics.String(), "tmux attach -t proj-grove-fix-auth") {
		t.Fatalf("diagnostics = %q, want an attach hint", diagnostics.String())
	}
}

func TestPrepareSessionAddsOnlyMissingConfiguredWindows(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	cwd := t.TempDir()
	if err := tmuxx.CreateSession("proj-grove-adopted", cwd, []string{"zsh", "shell"}); err != nil {
		t.Fatal(err)
	}
	result, err := PrepareSession(SessionOptions{
		Name: "proj-grove-adopted", WorkingDir: cwd, Windows: []string{"edit", "shell", "server"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Created || strings.Join(result.WindowsCreated, ",") != "edit,server" {
		t.Fatalf("result = %+v, want only edit and server created", result)
	}
	windows, err := tmuxx.ListWindows("proj-grove-adopted")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(windows, ","); got != "zsh,shell,edit,server" {
		t.Fatalf("windows = %q, want existing windows preserved and missing appended", got)
	}
	for _, line := range ft.Lines(t) {
		if strings.HasPrefix(line, "kill-") {
			t.Fatalf("unexpected destructive tmux call %q", line)
		}
	}
}

func TestSessionStatusForReportsSelectedWindowBusy(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	_, err := PrepareSession(SessionOptions{
		Prefix: "proj-", RepoName: "grove", Title: "review", WorkingDir: t.TempDir(), Windows: []string{"agent"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ft.SetPaneCommand(t, "codex")

	status := SessionStatusFor("proj-", "grove", "review", "agent", true)
	if !status.Active || !status.WindowBusy || status.Session == nil {
		t.Fatalf("status = %+v, want an active session with a busy selected window", status)
	}
	if *status.Session != "proj-grove-review" || status.WindowColumn != "busy" {
		t.Fatalf("status = %+v, want convention name and busy column", status)
	}
}

func TestPrepareSessionSkipsWhenTmuxIsUnavailable(t *testing.T) {
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	var diagnostics bytes.Buffer
	result, err := PrepareSession(SessionOptions{Prefix: "proj-", RepoName: "grove", Title: "task", Err: &diagnostics})
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "" || result.Created {
		t.Fatalf("result = %+v, want an empty skipped result", result)
	}
	if !strings.Contains(diagnostics.String(), "skipping session setup") {
		t.Fatalf("diagnostics = %q, want skip notice", diagnostics.String())
	}
}

func TestPrepareSessionAcceptsExactProjectSessionName(t *testing.T) {
	testutil.NewFakeTmux(t)
	result, err := PrepareSession(SessionOptions{
		Name: "proj-api", WorkingDir: t.TempDir(), Windows: []string{"edit", "shell"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "proj-api" || !result.Created {
		t.Fatalf("result = %+v, want exact project session name without worktree suffix", result)
	}
}
