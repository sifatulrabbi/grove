// Package tmuxx wraps the tmux binary via os/exec to create and attach to
// detached sessions with a fixed set of windows.
package tmuxx

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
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

// execAttach performs the actual process replacement for an outside-tmux
// attach. It is a variable so tests can substitute a non-destructive stub;
// production code never overrides it, so real behaviour is unchanged.
var execAttach = func(bin, name string) error {
	// Replace the grove process so tmux owns the controlling terminal.
	return syscall.Exec(bin, []string{"tmux", "attach-session", "-t", name}, os.Environ())
}

// Attach connects the current terminal to the session. Inside tmux it uses
// switch-client; outside it replaces the current process with an
// attach-session so tmux takes over the terminal.
func Attach(name string) error {
	if os.Getenv("TMUX") != "" {
		return tmux("switch-client", "-t", name)
	}
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return ErrNotInstalled
	}
	return execAttach(bin, name)
}

func tmux(args ...string) error {
	cmd := exec.Command("tmux", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrNotInstalled
		}
		return err
	}
	return nil
}
