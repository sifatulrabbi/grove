package tmuxx

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

// None of these tests call t.Parallel(): they mutate process-wide state
// (PATH) via t.Setenv, which panics if used from a parallel test.

func TestAvailable(t *testing.T) {
	t.Run("stub on PATH", func(t *testing.T) {
		testutil.NewFakeTmux(t)
		if !Available() {
			t.Error("Available() = false, want true with stub on PATH")
		}
	})
	t.Run("nothing on PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if Available() {
			t.Error("Available() = true, want false with empty PATH")
		}
	})
}

func TestSessionExists(t *testing.T) {
	ft := testutil.NewFakeTmux(t)

	if SessionExists("nope") {
		t.Error("SessionExists(nope) = true, want false before any session is created")
	}

	if err := CreateSession("mysess", t.TempDir(), nil); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if !SessionExists("mysess") {
		t.Error("SessionExists(mysess) = false, want true after CreateSession")
	}
	if SessionExists("other") {
		t.Error("SessionExists(other) = true, want false for an unrelated name")
	}
	_ = ft
}

func TestCreateSessionNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := CreateSession("sess", "/cwd", []string{"edit", "shell"})
	if err != ErrNotInstalled {
		t.Fatalf("CreateSession() error = %v, want ErrNotInstalled", err)
	}
}

func TestCreateSessionDefaultWindow(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	cwd := filepath.Join(t.TempDir(), "wt")

	if err := CreateSession("sess", cwd, nil); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}

	want := []string{
		"new-session -d -s sess -n shell -c " + cwd,
	}
	assertLines(t, ft.Lines(t), want)
}

func TestCreateSessionFourWindows(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	cwd := filepath.Join(t.TempDir(), "wt")
	windows := []string{"edit", "shell", "server", "claude"}

	if err := CreateSession("proj-repo-title", cwd, windows); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}

	want := []string{
		"new-session -d -s proj-repo-title -n edit -c " + cwd,
		"new-window -t =proj-repo-title -n shell -c " + cwd,
		"new-window -t =proj-repo-title -n server -c " + cwd,
		"new-window -t =proj-repo-title -n claude -c " + cwd,
	}
	assertLines(t, ft.Lines(t), want)
}

func TestCreateWindowTargetsExistingSessionExactly(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	cwd := filepath.Join(t.TempDir(), "wt")
	if err := CreateSession("proj-repo", cwd, []string{"zsh"}); err != nil {
		t.Fatal(err)
	}
	if err := CreateWindow("proj-repo", "edit", cwd); err != nil {
		t.Fatal(err)
	}
	assertLines(t, ft.Lines(t), []string{
		"new-session -d -s proj-repo -n zsh -c " + cwd,
		"new-window -t =proj-repo -n edit -c " + cwd,
	})
	windows, err := ListWindows("proj-repo")
	if err != nil {
		t.Fatal(err)
	}
	assertLines(t, windows, []string{"zsh", "edit"})
}

func TestCreateSessionPropagatesError(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	ft.Fail(t, 1)

	err := CreateSession("sess", "/cwd", []string{"edit", "shell"})
	if err == nil {
		t.Fatal("CreateSession() error = nil, want non-nil when tmux exits nonzero")
	}
	// Only the first (new-session) call should have been attempted; the
	// failure must stop the window-creation loop from running.
	if lines := ft.Lines(t); len(lines) != 1 {
		t.Errorf("stub invocations = %v, want exactly 1 (new-session only)", lines)
	}
}

func TestShellSingleQuote(t *testing.T) {
	cases := map[string]string{
		"":                        "''",
		"hello":                   "'hello'",
		"/goal do the thing":      "'/goal do the thing'",
		"it's done":               `'it'\''s done'`,
		"'":                       `''\'''`,
		"a'b'c":                   `'a'\''b'\''c'`,
		"$(rm -rf /) `whoami`":    "'$(rm -rf /) `whoami`'",
		"semicolons; and | pipes": "'semicolons; and | pipes'",
	}
	for in, want := range cases {
		if got := ShellSingleQuote(in); got != want {
			t.Errorf("ShellSingleQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsShell(t *testing.T) {
	shells := []string{"zsh", "bash", "sh", "fish", "dash", "ksh", "-zsh", "-bash", "-sh"}
	for _, s := range shells {
		if !IsShell(s) {
			t.Errorf("IsShell(%q) = false, want true", s)
		}
	}
	nonShells := []string{"node", "claude", "claude-fable", "vim", "python", "", "zshrc", "-node"}
	for _, s := range nonShells {
		if IsShell(s) {
			t.Errorf("IsShell(%q) = true, want false", s)
		}
	}
}

func TestListWindows(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	cwd := t.TempDir()
	windows := []string{"edit", "shell", "server", "claude"}
	if err := CreateSession("proj-repo-title", cwd, windows); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}

	got, err := ListWindows("proj-repo-title")
	if err != nil {
		t.Fatalf("ListWindows() error = %v", err)
	}
	assertLines(t, got, windows)
	_ = ft

	// An unrelated session has no recorded windows.
	empty, err := ListWindows("proj-repo-other")
	if err != nil {
		t.Fatalf("ListWindows(other) error = %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("ListWindows(other) = %v, want empty", empty)
	}
}

func TestPaneCurrentCommandDefaultIsShell(t *testing.T) {
	testutil.NewFakeTmux(t)
	got, err := PaneCurrentCommand("proj-x:claude")
	if err != nil {
		t.Fatalf("PaneCurrentCommand() error = %v", err)
	}
	if got != "zsh" {
		t.Errorf("PaneCurrentCommand() = %q, want default zsh", got)
	}
	if !IsShell(got) {
		t.Errorf("default pane command %q should read as a shell", got)
	}
}

func TestPaneCurrentCommandBusy(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	ft.SetPaneCommand(t, "node")
	got, err := PaneCurrentCommand("proj-x:claude")
	if err != nil {
		t.Fatalf("PaneCurrentCommand() error = %v", err)
	}
	if got != "node" {
		t.Errorf("PaneCurrentCommand() = %q, want node", got)
	}
	if IsShell(got) {
		t.Errorf("busy pane command %q must not read as a shell", got)
	}
}

func TestSendKeysLiteralAndEnter(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	line := "if command -v claude-fable >/dev/null 2>&1; then claude-fable 'hi'; else claude 'hi'; fi"
	if err := SendKeysLiteral("proj-x:claude", line); err != nil {
		t.Fatalf("SendKeysLiteral() error = %v", err)
	}
	if err := SendEnter("proj-x:claude"); err != nil {
		t.Fatalf("SendEnter() error = %v", err)
	}
	want := []string{
		"send-keys -t =proj-x:=claude -l -- " + line,
		"send-keys -t =proj-x:=claude Enter",
	}
	assertLines(t, ft.Lines(t), want)
}

func TestSendKeysLiteralChunksLongUTF8Input(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	line := strings.Repeat("word—", 300)
	if len([]byte(line)) <= 1024 {
		t.Fatal("test input must exceed tmux's 1024-byte send-keys limit")
	}

	if err := SendKeysLiteral("proj-x:agent-claude", line); err != nil {
		t.Fatalf("SendKeysLiteral() error = %v", err)
	}

	const prefix = "send-keys -t =proj-x:=agent-claude -l -- "
	var chunks []string
	for _, call := range ft.Lines(t) {
		if !strings.HasPrefix(call, prefix) {
			continue
		}
		chunk := strings.TrimPrefix(call, prefix)
		if len([]byte(chunk)) > 1024 {
			t.Errorf("send-keys chunk is %d bytes, want at most 1024", len([]byte(chunk)))
		}
		chunks = append(chunks, chunk)
	}
	if len(chunks) < 2 {
		t.Fatalf("send-keys calls = %d, want multiple chunks for %d-byte input", len(chunks), len([]byte(line)))
	}
	if got := strings.Join(chunks, ""); got != line {
		t.Errorf("reassembled input differs from original: got %d bytes, want %d", len([]byte(got)), len([]byte(line)))
	}
}

func TestSendKeysLiteralTerminatesOptionsForEveryChunk(t *testing.T) {
	for _, optionLike := range []string{"-R", "--not-a-tmux-option"} {
		t.Run(optionLike, func(t *testing.T) {
			ft := testutil.NewFakeTmux(t)
			line := strings.Repeat("a", 1000) + optionLike + strings.Repeat("界", 400)
			if err := SendKeysLiteral("proj-x:agent-codex", line); err != nil {
				t.Fatalf("SendKeysLiteral() error = %v", err)
			}

			const prefix = "send-keys -t =proj-x:=agent-codex -l -- "
			var chunks []string
			for _, call := range ft.Lines(t) {
				if strings.HasPrefix(call, prefix) {
					chunks = append(chunks, strings.TrimPrefix(call, prefix))
				}
			}
			if len(chunks) < 3 {
				t.Fatalf("chunks = %q, want at least three chunks", chunks)
			}
			if !strings.HasPrefix(chunks[1], optionLike) {
				t.Fatalf("second chunk = %q, want option-like prefix %q", chunks[1], optionLike)
			}
			if got := strings.Join(chunks, ""); got != line {
				t.Fatalf("reassembled input differs from original")
			}
		})
	}
}

func TestSendKeysLiteralRejectsMalformedUTF8BeforeSending(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	err := SendKeysLiteral("proj-x:agent-codex", strings.Repeat(string([]byte{0x80}), 1001))
	if err == nil || !strings.Contains(err.Error(), "valid UTF-8") {
		t.Fatalf("SendKeysLiteral() error = %v, want clear UTF-8 error", err)
	}
	if calls := ft.Lines(t); len(calls) != 0 {
		t.Fatalf("tmux calls = %v, want none for malformed input", calls)
	}
}

func TestEnterWithoutHandshakeDoesNotAcknowledgeLaunch(t *testing.T) {
	testutil.NewFakeTmux(t)
	const target = "proj-x:agent-codex"
	if err := SendKeysLiteral(target, "printf done"); err != nil {
		t.Fatal(err)
	}
	if err := SendEnter(target); err != nil {
		t.Fatal(err)
	}
	got, err := PaneOption(target, "@grove_launch_ack")
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("acknowledgement = %q, want empty for a line without the handshake", got)
	}
}

func TestPaneOperationsTargetSessionAndWindowExactly(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	if _, err := PaneCurrentCommand("proj-api:agent-codex"); err != nil {
		t.Fatal(err)
	}
	if _, err := CapturePane("proj-api:agent-codex"); err != nil {
		t.Fatal(err)
	}
	wantTargets := []string{
		"display-message -p -t =proj-api:=agent-codex #{pane_current_command}",
		"capture-pane -p -J -t =proj-api:=agent-codex",
	}
	for _, want := range wantTargets {
		found := false
		for _, line := range ft.Lines(t) {
			if line == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("tmux calls = %v, want exact target call %q", ft.Lines(t), want)
		}
	}
}

func TestDottedSessionNameIsCanonicalBeforeCreationAndLookup(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	if err := CreateSession("proj-api-v1.2", t.TempDir(), []string{"shell"}); err != nil {
		t.Fatal(err)
	}
	if !SessionExists("proj-api-v1.2") {
		t.Fatal("SessionExists(raw dotted name) = false, want canonical lookup")
	}
	want := []string{
		"new-session -d -s proj-api-v1_2 -n shell",
		"has-session -t =proj-api-v1_2",
	}
	log := strings.Join(ft.Lines(t), "\n")
	for _, prefix := range want {
		if !strings.Contains(log, prefix) {
			t.Errorf("tmux calls = %v, want %q", ft.Lines(t), prefix)
		}
	}
}

// TestSessionExistsIsExactNotPrefix guards the High-severity fix: tmux -t
// resolves exact-then-PREFIX, so without the "=" prefix has-session for a
// prefix of a live session wrongly succeeds. With only proj-repo-fix-auth live,
// SessionExists("proj-repo-fix") must be false.
func TestSessionExistsIsExactNotPrefix(t *testing.T) {
	testutil.NewFakeTmux(t)
	if err := CreateSession("proj-repo-fix-auth", t.TempDir(), nil); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if !SessionExists("proj-repo-fix-auth") {
		t.Error("SessionExists(exact) = false, want true")
	}
	if SessionExists("proj-repo-fix") {
		t.Error("SessionExists(proj-repo-fix) = true, want false: only proj-repo-fix-auth is live, and lookups must be exact-match")
	}
}

// TestKillSessionIsExactNotPrefix guards that killing a name that is only a
// PREFIX of a live session does not destroy that longer session.
func TestKillSessionIsExactNotPrefix(t *testing.T) {
	testutil.NewFakeTmux(t)
	if err := CreateSession("proj-repo-fix-auth", t.TempDir(), nil); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	// grove only calls KillSession after an exact SessionExists, but assert the
	// primitive directly: killing the prefix must not touch proj-repo-fix-auth.
	_ = KillSession("proj-repo-fix")
	if !SessionExists("proj-repo-fix-auth") {
		t.Error("proj-repo-fix-auth was killed by KillSession(proj-repo-fix); exact-match kill must not touch a prefix-colliding session")
	}
}

func TestKillSession(t *testing.T) {
	ft := testutil.NewFakeTmux(t)
	if err := CreateSession("proj-kill-me", t.TempDir(), nil); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if !SessionExists("proj-kill-me") {
		t.Fatal("session should exist before kill")
	}
	if err := KillSession("proj-kill-me"); err != nil {
		t.Fatalf("KillSession() error = %v", err)
	}
	if SessionExists("proj-kill-me") {
		t.Error("session still exists after KillSession")
	}
	_ = ft
}

func assertLines(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("invocations = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("invocation[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
