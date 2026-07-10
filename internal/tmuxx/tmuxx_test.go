package tmuxx

import (
	"path/filepath"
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
		"new-window -t proj-repo-title -n shell -c " + cwd,
		"new-window -t proj-repo-title -n server -c " + cwd,
		"new-window -t proj-repo-title -n claude -c " + cwd,
	}
	assertLines(t, ft.Lines(t), want)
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
