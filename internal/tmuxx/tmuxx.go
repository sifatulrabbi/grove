// Package tmuxx wraps the tmux binary via os/exec to create detached
// sessions with a fixed set of windows. It never attaches or connects the
// caller's terminal to a session -- callers are responsible for telling the
// user how to attach themselves.
package tmuxx

import (
	"errors"
	"os"
	"os/exec"
)

// ErrNotInstalled is returned when the tmux binary cannot be found.
var ErrNotInstalled = errors.New("tmux is not installed")

// Available reports whether a tmux binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("tmux")
	return err == nil
}

// SessionExists reports whether a tmux session with the given name exists.
func SessionExists(name string) bool {
	cmd := exec.Command("tmux", "has-session", "-t", name)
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

	if err := tmux("new-session", "-d", "-s", name, "-n", windows[0], "-c", cwd); err != nil {
		return err
	}
	for _, w := range windows[1:] {
		if err := tmux("new-window", "-t", name, "-n", w, "-c", cwd); err != nil {
			return err
		}
	}
	return nil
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
