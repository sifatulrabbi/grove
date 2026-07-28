// Package tmuxx wraps the tmux binary via os/exec. Workspace preparation uses
// detached sessions; the explicit open command is the sole caller that
// connects the user's terminal.
package tmuxx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"
)

// ErrNotInstalled is returned when the tmux binary cannot be found.
var ErrNotInstalled = errors.New("tmux is not installed")

// Available reports whether a tmux binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("tmux")
	return err == nil
}

// SessionExists reports whether a tmux session with exactly the given name
// exists. The "=" prefix forces tmux's exact-match target lookup: without it,
// tmux falls back to PREFIX matching (so has-session -t proj-repo-fix would
// wrongly succeed when only proj-repo-fix-auth is live), which would make grove
// operate on the wrong session.
func SessionExists(name string) bool {
	name = NormalizeSessionName(name)
	cmd := exec.Command("tmux", "has-session", "-t", "="+name)
	return cmd.Run() == nil
}

// CreateSession creates a detached session named name with one window per
// entry in windows, each a plain shell started in cwd. If windows is empty a
// single "shell" window is used.
func CreateSession(name, cwd string, windows []string) error {
	if !Available() {
		return ErrNotInstalled
	}
	if len(windows) == 0 {
		windows = []string{"shell"}
	}
	name = NormalizeSessionName(name)

	if err := tmux("new-session", "-d", "-s", name, "-n", windows[0], "-c", cwd); err != nil {
		return err
	}
	// The session now exists under exactly `name`; target it with the "="
	// exact-match prefix so a prefix-colliding session (e.g. an existing
	// <name>-suffix) can never receive these windows.
	for _, w := range windows[1:] {
		if err := tmux("new-window", "-t", "="+name, "-n", w, "-c", cwd); err != nil {
			return err
		}
	}
	return nil
}

// ListWindows returns the window names of the given session in tmux's window
// order. A session with no windows (or a missing session) yields nil.
func ListWindows(session string) ([]string, error) {
	session = NormalizeSessionName(session)
	out, err := tmuxOutput("list-windows", "-t", "="+session, "-F", "#{window_name}")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// PaneCurrentCommand returns the command currently running in the active pane
// of target (e.g. "session:window"), via
// `tmux display-message -p -t =session:=window '#{pane_current_command}'`. It is used
// as the double-launch guard: a shell means the pane is idle and ready for a
// launch; anything else means a program is already running there. Both parts
// carry tmux's "=" exact-match prefix so neither a prefix-colliding session nor
// a prefix-colliding window can receive the operation.
func PaneCurrentCommand(target string) (string, error) {
	return tmuxOutput("display-message", "-p", "-t", exactTarget(target), "#{pane_current_command}")
}

// CapturePane returns the visible text of target's pane (e.g. "session:window")
// via `tmux capture-pane -p -J -t =<target>`. It is used to watch for Claude
// Code's folder-trust prompt. The "=" exact-match prefix matches every other
// session-bearing target.
func CapturePane(target string) (string, error) {
	// -J joins wrapped lines, so a marker that spans a soft line-wrap in a
	// narrow pane still matches as one contiguous substring.
	return tmuxOutput("capture-pane", "-p", "-J", "-t", exactTarget(target))
}

// SendKeysLiteral sends s to target as literal text (`send-keys -l`), so tmux
// does not interpret any word as a key name. Long input is split below tmux's
// 1024-byte argument limit without breaking UTF-8 characters. Callers send a
// separate Enter via SendEnter to submit the line. The "=" exact-match prefix
// guards against typing into a prefix-colliding session's window.
func SendKeysLiteral(target, s string) error {
	const maxChunkBytes = 1000
	if !utf8.ValidString(s) {
		return fmt.Errorf("send literal keys: input is not valid UTF-8")
	}
	target = exactTarget(target)
	if s == "" {
		return tmux("send-keys", "-t", target, "-l", "--", s)
	}
	for len(s) > 0 {
		end := min(len(s), maxChunkBytes)
		for end < len(s) && !utf8.RuneStart(s[end]) {
			end--
		}
		if err := tmux("send-keys", "-t", target, "-l", "--", s[:end]); err != nil {
			return err
		}
		s = s[end:]
	}
	return nil
}

// ClearPaneOption removes a pane-scoped tmux user option. Missing options are
// ignored so callers can safely clear stale acknowledgements before a launch.
func ClearPaneOption(target, option string) error {
	return tmux("set-option", "-p", "-q", "-u", "-t", exactTarget(target), option)
}

// PaneOption returns a pane-scoped tmux user option, or an empty string when it
// is unset. The exact target prevents reading an acknowledgement from a
// prefix-colliding window.
func PaneOption(target, option string) (string, error) {
	return tmuxOutput("show-options", "-p", "-q", "-v", "-t", exactTarget(target), option)
}

// SendEnter sends a single Enter key press to target (submitting a line
// previously typed with SendKeysLiteral).
func SendEnter(target string) error {
	return tmux("send-keys", "-t", exactTarget(target), "Enter")
}

// exactTarget converts Grove's human-readable session[:window] spelling to a
// tmux target that requires exact matches for every named component. A leading
// "=" on only the complete string is insufficient for windows: tmux applies it
// to the session component but may still prefix-match the window component.
func exactTarget(target string) string {
	target = strings.TrimPrefix(target, "=")
	session, window, hasWindow := strings.Cut(target, ":")
	session = NormalizeSessionName(session)
	if !hasWindow {
		return "=" + session
	}
	window = strings.TrimPrefix(window, "=")
	return "=" + session + ":=" + window
}

// KillSession kills the tmux session with exactly the given name. Callers
// should confirm it exists (via SessionExists) first. The "=" exact-match
// prefix is critical: without it, killing "proj-repo-fix" would kill a live
// "proj-repo-fix-auth" via tmux's prefix matching.
func KillSession(name string) error {
	return tmux("kill-session", "-t", "="+NormalizeSessionName(name))
}

// NormalizeSessionName mirrors tmux's canonicalization of target delimiters.
// Doing this before creation keeps Grove's reported name identical to the name
// later exact-match lookups must use.
func NormalizeSessionName(name string) string {
	return strings.NewReplacer(".", "_", ":", "_").Replace(name)
}

// IsShell reports whether cmd (as reported by pane_current_command) is an
// interactive shell sitting at a prompt, tolerating the login-shell dash
// prefix (e.g. "-zsh"). Only when the pane runs a shell is it safe to launch
// the Claude CLI there.
func IsShell(cmd string) bool {
	switch strings.TrimPrefix(cmd, "-") {
	case "zsh", "bash", "sh", "fish", "dash", "ksh":
		return true
	default:
		return false
	}
}

// ShellSingleQuote wraps s in single quotes safe for a POSIX shell, escaping
// any embedded single quote via the close-quote/escaped-quote/reopen idiom
// ('\”). The result is a single shell word that reproduces s verbatim, so a
// kickoff message typed into the interactive claude window is passed as one
// argument no matter what characters (spaces, quotes, $, ;) it contains.
func ShellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func tmux(args ...string) error {
	cmd := exec.Command("tmux", args...)
	cmd.Stdin = os.Stdin
	// grove's stdout is reserved for machine-readable output (the worktree
	// path); anything tmux prints must not end up there.
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrNotInstalled
		}
		return err
	}
	return nil
}

// tmuxOutput runs a tmux command whose stdout carries data grove needs to
// read back (e.g. window names, a pane command), returning trimmed stdout. It
// keeps that stdout out of grove's own stdout, unlike tmux(), which mirrors it
// to stderr.
func tmuxOutput(args ...string) (string, error) {
	cmd := exec.Command("tmux", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", ErrNotInstalled
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(out.String()), nil
}
