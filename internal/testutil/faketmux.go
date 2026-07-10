package testutil

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeTmuxScript is a POSIX shell stand-in for the real tmux binary. It
// records every invocation's argv to $TMUX_FAKE_LOG (one call per line,
// space-joined) and tracks "live" session names in $TMUX_FAKE_STATE so
// has-session/new-session behave consistently across multiple invocations
// within a test, without needing a real tmux server.
//
// $TMUX_FAKE_EXIT_CODE, when set to a nonzero value, forces every call to
// fail with that exit code instead of running its normal simulated logic,
// so error paths can be exercised.
const fakeTmuxScript = `#!/bin/sh
if [ -n "$TMUX_FAKE_LOG" ]; then
  printf '%s\n' "$*" >> "$TMUX_FAKE_LOG"
fi

if [ -n "$TMUX_FAKE_EXIT_CODE" ] && [ "$TMUX_FAKE_EXIT_CODE" != "0" ]; then
  exit "$TMUX_FAKE_EXIT_CODE"
fi

case "$1" in
  has-session)
    # tmux has-session -t NAME
    name="$3"
    if [ -f "$TMUX_FAKE_STATE" ] && grep -qxF "$name" "$TMUX_FAKE_STATE" 2>/dev/null; then
      exit 0
    fi
    exit 1
    ;;
  new-session)
    # tmux new-session -d -s NAME -n WIN -c CWD
    name="$4"
    if [ -n "$TMUX_FAKE_STATE" ]; then
      printf '%s\n' "$name" >> "$TMUX_FAKE_STATE"
    fi
    exit 0
    ;;
  *)
    exit 0
    ;;
esac
`

// FakeTmux is a handle onto a fake tmux binary installed on PATH for the
// duration of the current test.
type FakeTmux struct {
	Dir       string // directory containing the fake "tmux" executable
	LogPath   string // records one line per invocation (space-joined argv)
	StatePath string // newline-separated list of "live" session names
}

// NewFakeTmux writes a fake tmux binary into a fresh directory and prepends
// that directory to PATH (via t.Setenv, restored automatically at test end),
// so exec.LookPath("tmux") and exec.Command("tmux", ...) in the code under
// test resolve to the stub. It must not be used from parallel tests (it
// calls t.Setenv).
func NewFakeTmux(t *testing.T) *FakeTmux {
	t.Helper()

	dir := t.TempDir()
	f := &FakeTmux{
		Dir:       dir,
		LogPath:   filepath.Join(dir, "tmux.log"),
		StatePath: filepath.Join(dir, "tmux.sessions"),
	}
	if err := os.WriteFile(f.LogPath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed log: %v", err)
	}
	if err := os.WriteFile(f.StatePath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(fakeTmuxScript), 0o755); err != nil {
		t.Fatalf("faketmux: write stub: %v", err)
	}

	t.Setenv("TMUX_FAKE_LOG", f.LogPath)
	t.Setenv("TMUX_FAKE_STATE", f.StatePath)
	t.Setenv("TMUX_FAKE_EXIT_CODE", "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return f
}

// Fail makes every subsequent stub invocation exit with code instead of
// performing its normal simulated behaviour.
func (f *FakeTmux) Fail(t *testing.T, code int) {
	t.Helper()
	t.Setenv("TMUX_FAKE_EXIT_CODE", strconv.Itoa(code))
}

// Lines returns the recorded argv (space-joined) of every invocation so far,
// in call order. Fixture paths used in tests should avoid spaces, since
// lines are space-joined.
func (f *FakeTmux) Lines(t *testing.T) []string {
	t.Helper()
	return readNonEmptyLines(t, f.LogPath)
}

// Sessions returns the session names the stub currently treats as live
// (i.e. would answer has-session successfully for).
func (f *FakeTmux) Sessions(t *testing.T) []string {
	t.Helper()
	return readNonEmptyLines(t, f.StatePath)
}

func readNonEmptyLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("faketmux: read %s: %v", path, err)
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// PathWithoutRealTmux returns the current PATH with any directory that
// contains a real "tmux" executable removed, so a test can force
// tmux-not-found behaviour deterministically while keeping other tools
// (e.g. git) that live elsewhere on PATH available.
func PathWithoutRealTmux() string {
	var kept []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "tmux")); err == nil && !info.IsDir() {
			continue
		}
		kept = append(kept, dir)
	}
	return strings.Join(kept, string(os.PathListSeparator))
}
