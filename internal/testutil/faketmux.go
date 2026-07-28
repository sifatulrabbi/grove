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
// has-session/new-session/kill-session behave consistently across multiple
// invocations within a test, without needing a real tmux server. Windows
// created via new-session/new-window are recorded (session<TAB>window) in
// $TMUX_FAKE_WINDOWS so list-windows can report them.
//
// display-message (used for the #{pane_current_command} double-launch guard)
// echoes $TMUX_FAKE_PANE_CMD, defaulting to "zsh" (an idle shell) so a fresh
// session is launch-ready. After Enter is sent it reports "agent" by default,
// simulating a successful launch; a test can set the pane command explicitly
// to keep it at a shell or simulate an already-busy pane.
//
// capture-pane (used by the folder-trust watcher) returns scripted pane frames
// from $TMUX_FAKE_PANE_DIR (files named 0, 1, 2, ...), advancing a counter in
// $TMUX_FAKE_PANE_IDX on each call and sticking on the last frame. When no
// frames are scripted it returns running-UI chrome so the watcher treats the
// pane as already-past-trust and exits immediately (keeping unrelated
// --open-claude tests fast).
//
// Target (-t) resolution faithfully models real tmux: a bare name matches a
// live session EXACTLY first, then by PREFIX (so "proj-repo-fix" would resolve
// to a live "proj-repo-fix-auth"); a "="-prefixed name matches EXACTLY only.
// grove must therefore pass "=name" for every session-bearing target, and this
// stub is what proves it -- flipping grove back to bare names makes the
// prefix-collision regression tests fail.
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

tab=$(printf '\t')

# resolve_session <target-token>: print the matched live session name and
# return 0, or return 1 if none matches. Any ":window" suffix must be stripped
# by the caller. Models tmux's exact-then-prefix rule; "=" forces exact-only.
resolve_session() {
  _tok="$1"
  case "$_tok" in
    =*) _exact=1; _name="${_tok#=}" ;;
    *)  _exact=0; _name="$_tok" ;;
  esac
  if [ -f "$TMUX_FAKE_STATE" ] && grep -qxF "$_name" "$TMUX_FAKE_STATE" 2>/dev/null; then
    printf '%s\n' "$_name"; return 0
  fi
  [ "$_exact" = "1" ] && return 1
  if [ -f "$TMUX_FAKE_STATE" ]; then
    while IFS= read -r _s; do
      [ -z "$_s" ] && continue
      case "$_s" in
        "$_name"*) printf '%s\n' "$_s"; return 0 ;;
      esac
    done < "$TMUX_FAKE_STATE"
  fi
  return 1
}

case "$1" in
  has-session)
    # tmux has-session -t TARGET
    resolve_session "${3%%:*}" >/dev/null && exit 0
    exit 1
    ;;
  new-session)
    # tmux new-session -d -s NAME -n WIN -c CWD  (NAME is exact, never "="-prefixed)
    name="$4"
    win="$6"
    if [ -n "$TMUX_FAKE_STATE" ]; then
      printf '%s\n' "$name" >> "$TMUX_FAKE_STATE"
    fi
    if [ -n "$TMUX_FAKE_WINDOWS" ] && [ -n "$win" ]; then
      printf '%s%s%s\n' "$name" "$tab" "$win" >> "$TMUX_FAKE_WINDOWS"
    fi
    exit 0
    ;;
  new-window)
    # tmux new-window -t TARGET -n WIN -c CWD
    name=$(resolve_session "${3%%:*}") || name="${3#=}"
    win="$5"
    if [ -n "$TMUX_FAKE_WINDOWS" ] && [ -n "$win" ]; then
      printf '%s%s%s\n' "$name" "$tab" "$win" >> "$TMUX_FAKE_WINDOWS"
    fi
    exit 0
    ;;
  list-windows)
    # tmux list-windows -t TARGET -F #{window_name}
    name=$(resolve_session "${3%%:*}") || exit 0
    if [ -n "$TMUX_FAKE_WINDOWS" ] && [ -f "$TMUX_FAKE_WINDOWS" ]; then
      while IFS="$tab" read -r s w; do
        if [ "$s" = "$name" ]; then
          printf '%s\n' "$w"
        fi
      done < "$TMUX_FAKE_WINDOWS"
    fi
    exit 0
    ;;
  list-sessions)
    # tmux list-sessions -F #{session_name}
    if [ -n "$TMUX_FAKE_STATE" ] && [ -f "$TMUX_FAKE_STATE" ]; then
      cat "$TMUX_FAKE_STATE"
    fi
    exit 0
    ;;
  display-message)
    # tmux display-message -p -t TARGET #{pane_current_command}
    raw_target="${4#=}"
    target_session="${raw_target%%:*}"
    target_window="${raw_target#*:}"
    target_window="${target_window#=}"
    target="$target_session:$target_window"
    if [ -n "$TMUX_FAKE_PANE_COMMANDS" ] && [ -f "$TMUX_FAKE_PANE_COMMANDS" ]; then
      while IFS="$tab" read -r pane_target pane_cmd; do
        if [ "$pane_target" = "$target" ]; then
          printf '%s\n' "$pane_cmd"
          exit 0
        fi
      done < "$TMUX_FAKE_PANE_COMMANDS"
    fi
    if [ -n "$TMUX_FAKE_PANE_CMD" ]; then
      printf '%s\n' "$TMUX_FAKE_PANE_CMD"
    elif [ -n "$TMUX_FAKE_SUBMITTED" ] && [ -f "$TMUX_FAKE_SUBMITTED" ] && grep -qxF "$target" "$TMUX_FAKE_SUBMITTED" 2>/dev/null; then
      printf '%s\n' "agent"
    else
      printf '%s\n' "zsh"
    fi
    exit 0
    ;;
  send-keys)
    # Record targets that received Enter so later pane probes can model the
    # launched process replacing the shell.
    if [ "$4" = "Enter" ] && [ -n "$TMUX_FAKE_SUBMITTED" ]; then
      raw_target="${3#=}"
      target_session="${raw_target%%:*}"
      target_window="${raw_target#*:}"
      target_window="${target_window#=}"
      printf '%s:%s\n' "$target_session" "$target_window" >> "$TMUX_FAKE_SUBMITTED"
    fi
    exit 0
    ;;
  capture-pane)
    # tmux capture-pane -p -t TARGET
    if [ -n "$TMUX_FAKE_PANE_DIR" ] && [ -n "$(ls -A "$TMUX_FAKE_PANE_DIR" 2>/dev/null)" ]; then
      idx=$(cat "$TMUX_FAKE_PANE_IDX" 2>/dev/null)
      [ -z "$idx" ] && idx=0
      if [ -f "$TMUX_FAKE_PANE_DIR/$idx" ]; then
        cat "$TMUX_FAKE_PANE_DIR/$idx"
        echo $((idx + 1)) > "$TMUX_FAKE_PANE_IDX"
      else
        last=$(ls "$TMUX_FAKE_PANE_DIR" | sort -n | tail -1)
        cat "$TMUX_FAKE_PANE_DIR/$last"
      fi
    else
      printf '%s\n' "claude running -- ? for shortcuts"
    fi
    exit 0
    ;;
  kill-session)
    # tmux kill-session -t TARGET
    name=$(resolve_session "${3%%:*}") || exit 1
    if [ -n "$TMUX_FAKE_STATE" ] && [ -f "$TMUX_FAKE_STATE" ]; then
      grep -vxF "$name" "$TMUX_FAKE_STATE" > "$TMUX_FAKE_STATE.tmp" 2>/dev/null
      mv "$TMUX_FAKE_STATE.tmp" "$TMUX_FAKE_STATE"
    fi
    exit 0
    ;;
  switch-client|attach)
    # Both connect forms must use an exact target.
    resolve_session "${3%%:*}" >/dev/null || exit 1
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
	Dir              string // directory containing the fake "tmux" executable
	LogPath          string // records one line per invocation (space-joined argv)
	StatePath        string // newline-separated list of "live" session names
	WindowsPath      string // records "session<TAB>window" for each created window
	PaneDir          string // scripted capture-pane frames (files named 0, 1, 2, ...)
	PaneIdxPath      string // current capture-pane frame index
	PaneCommandsPath string // target<TAB>command overrides for display-message
	SubmittedPath    string // targets that received an Enter key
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
		Dir:              dir,
		LogPath:          filepath.Join(dir, "tmux.log"),
		StatePath:        filepath.Join(dir, "tmux.sessions"),
		WindowsPath:      filepath.Join(dir, "tmux.windows"),
		PaneDir:          filepath.Join(dir, "panes"),
		PaneIdxPath:      filepath.Join(dir, "pane.idx"),
		PaneCommandsPath: filepath.Join(dir, "pane.commands"),
		SubmittedPath:    filepath.Join(dir, "tmux.submitted"),
	}
	if err := os.WriteFile(f.LogPath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed log: %v", err)
	}
	if err := os.WriteFile(f.StatePath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed state: %v", err)
	}
	if err := os.WriteFile(f.WindowsPath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed windows: %v", err)
	}
	if err := os.WriteFile(f.PaneCommandsPath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed pane commands: %v", err)
	}
	if err := os.WriteFile(f.SubmittedPath, nil, 0o644); err != nil {
		t.Fatalf("faketmux: seed submitted targets: %v", err)
	}
	if err := os.MkdirAll(f.PaneDir, 0o755); err != nil {
		t.Fatalf("faketmux: seed pane dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(fakeTmuxScript), 0o755); err != nil {
		t.Fatalf("faketmux: write stub: %v", err)
	}

	t.Setenv("TMUX_FAKE_LOG", f.LogPath)
	t.Setenv("TMUX_FAKE_STATE", f.StatePath)
	t.Setenv("TMUX_FAKE_WINDOWS", f.WindowsPath)
	t.Setenv("TMUX_FAKE_PANE_CMD", "")
	t.Setenv("TMUX_FAKE_PANE_DIR", f.PaneDir)
	t.Setenv("TMUX_FAKE_PANE_IDX", f.PaneIdxPath)
	t.Setenv("TMUX_FAKE_PANE_COMMANDS", f.PaneCommandsPath)
	t.Setenv("TMUX_FAKE_SUBMITTED", f.SubmittedPath)
	t.Setenv("TMUX_FAKE_EXIT_CODE", "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return f
}

// SetPaneFrames scripts the sequence of pane snapshots capture-pane returns:
// the first call yields frames[0], the next frames[1], and so on, sticking on
// the last frame once exhausted. With no frames set (the default), capture-pane
// returns running-UI chrome so the trust watcher exits immediately.
func (f *FakeTmux) SetPaneFrames(t *testing.T, frames ...string) {
	t.Helper()
	entries, err := os.ReadDir(f.PaneDir)
	if err != nil {
		t.Fatalf("faketmux: read pane dir: %v", err)
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(f.PaneDir, e.Name())); err != nil {
			t.Fatalf("faketmux: clear pane frame: %v", err)
		}
	}
	for i, fr := range frames {
		if err := os.WriteFile(filepath.Join(f.PaneDir, strconv.Itoa(i)), []byte(fr), 0o644); err != nil {
			t.Fatalf("faketmux: write pane frame %d: %v", i, err)
		}
	}
	if err := os.WriteFile(f.PaneIdxPath, []byte("0"), 0o644); err != nil {
		t.Fatalf("faketmux: reset pane idx: %v", err)
	}
}

// SetPaneCommand makes the stub's display-message report cmd as the claude
// window's #{pane_current_command}. A shell name (e.g. "zsh") reads as an idle,
// launch-ready pane; any other value (e.g. "node") reads as a busy pane, so the
// double-launch guard skips relaunching. The zero value ("") restores the
// default idle "zsh".
func (f *FakeTmux) SetPaneCommand(t *testing.T, cmd string) {
	t.Helper()
	t.Setenv("TMUX_FAKE_PANE_CMD", cmd)
}

// SetPaneCommandFor makes display-message report cmd for one exact
// session:window target while leaving other panes on the default response.
func (f *FakeTmux) SetPaneCommandFor(t *testing.T, target, cmd string) {
	t.Helper()
	line := target + "\t" + cmd + "\n"
	file, err := os.OpenFile(f.PaneCommandsPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("faketmux: open pane commands: %v", err)
	}
	defer file.Close()
	if _, err := file.WriteString(line); err != nil {
		t.Fatalf("faketmux: write pane command: %v", err)
	}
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
