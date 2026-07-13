package tmuxx

import (
	"errors"
	"os"
	"os/exec"
	"strings"
)

// ListSessions returns all live tmux session names in one invocation.
func ListSessions() ([]string, error) {
	out, err := tmuxOutput("list-sessions", "-F", "#{session_name}")
	if err != nil {
		// An installed tmux with no server is the normal empty-fleet state.
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "failed to connect to server") {
			return []string{}, nil
		}
		return nil, err
	}
	if out == "" {
		return []string{}, nil
	}
	return strings.Split(out, "\n"), nil
}

// SwitchOrAttach connects to exactly name. Inside tmux it switches the
// current client; outside tmux it attaches with inherited standard streams.
func SwitchOrAttach(name string) error {
	name = NormalizeSessionName(name)
	verb := "attach"
	if os.Getenv("TMUX") != "" {
		verb = "switch-client"
	}
	cmd := exec.Command("tmux", verb, "-t", "="+name)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrNotInstalled
		}
		return err
	}
	return nil
}
