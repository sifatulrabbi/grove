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

// Client describes one real tmux command target. Production uses the default
// tmux server by leaving SocketPath empty. Real integration tests can provide a
// unique socket path so every tmux operation is routed to an isolated server.
// This is deliberately a real tmux client, not a fake implementation.
type Client struct {
	Binary     string
	SocketPath string
}

// NewClient returns a tmux client using binary and, when non-empty, the
// explicitly selected server socket.
func NewClient(binary, socketPath string) Client {
	if binary == "" {
		binary = "tmux"
	}
	return Client{Binary: binary, SocketPath: socketPath}
}

// DefaultClient returns the production client. GROVE_TMUX_SOCKET is intended
// for real isolated integration environments: it changes only which tmux
// server the real binary addresses, never replacing tmux with a test double.
func DefaultClient() Client {
	return NewClient("tmux", os.Getenv("GROVE_TMUX_SOCKET"))
}

func (c Client) binaryName() string {
	if c.Binary == "" {
		return "tmux"
	}
	return c.Binary
}

func (c Client) command(args ...string) *exec.Cmd {
	if c.SocketPath == "" {
		return exec.Command(c.binaryName(), args...)
	}
	withSocket := make([]string, 0, len(args)+2)
	withSocket = append(withSocket, "-S", c.SocketPath)
	withSocket = append(withSocket, args...)
	return exec.Command(c.binaryName(), withSocket...)
}

// Available reports whether this client's real tmux binary is on PATH.
func (c Client) Available() bool {
	_, err := exec.LookPath(c.binaryName())
	return err == nil
}

// SessionExists reports whether a session exists on this client's server.
func (c Client) SessionExists(name string) bool {
	name = NormalizeSessionName(name)
	return c.command("has-session", "-t", "="+name).Run() == nil
}

// CreateSession creates a detached session on this client's server.
func (c Client) CreateSession(name, cwd string, windows []string) error {
	if !c.Available() {
		return ErrNotInstalled
	}
	if len(windows) == 0 {
		windows = []string{"shell"}
	}
	name = NormalizeSessionName(name)
	if err := c.run("new-session", "-d", "-s", name, "-n", windows[0], "-c", cwd); err != nil {
		return err
	}
	for _, window := range windows[1:] {
		if err := c.CreateWindow(name, window, cwd); err != nil {
			return err
		}
	}
	return nil
}

// CreateWindow adds one shell window to a session on this client's server.
func (c Client) CreateWindow(session, name, cwd string) error {
	return c.run("new-window", "-t", "="+NormalizeSessionName(session), "-n", name, "-c", cwd)
}

// ListWindows returns the window names of a session on this client's server.
func (c Client) ListWindows(session string) ([]string, error) {
	session = NormalizeSessionName(session)
	out, err := c.output("list-windows", "-t", "="+session, "-F", "#{window_name}")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// ListSessions returns all live sessions on this client's server.
func (c Client) ListSessions() ([]string, error) {
	out, err := c.output("list-sessions", "-F", "#{session_name}")
	if err != nil {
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

// PaneCurrentCommand returns the command running in a pane on this server.
func (c Client) PaneCurrentCommand(target string) (string, error) {
	return c.output("display-message", "-p", "-t", exactTarget(target), "#{pane_current_command}")
}

// CapturePane returns visible pane text from this client's server.
func (c Client) CapturePane(target string) (string, error) {
	return c.output("capture-pane", "-p", "-J", "-t", exactTarget(target))
}

// SendKeysLiteral sends literal text to a pane on this client's server.
func (c Client) SendKeysLiteral(target, s string) error {
	const maxChunkBytes = 1000
	if !utf8.ValidString(s) {
		return fmt.Errorf("send literal keys: input is not valid UTF-8")
	}
	target = exactTarget(target)
	if s == "" {
		return c.run("send-keys", "-t", target, "-l", "--", s)
	}
	for len(s) > 0 {
		end := min(len(s), maxChunkBytes)
		for end < len(s) && !utf8.RuneStart(s[end]) {
			end--
		}
		if err := c.run("send-keys", "-t", target, "-l", "--", s[:end]); err != nil {
			return err
		}
		s = s[end:]
	}
	return nil
}

// ClearPaneOption removes a pane option on this client's server.
func (c Client) ClearPaneOption(target, option string) error {
	return c.run("set-option", "-p", "-q", "-u", "-t", exactTarget(target), option)
}

// PaneOption reads a pane option on this client's server.
func (c Client) PaneOption(target, option string) (string, error) {
	return c.output("show-options", "-p", "-q", "-v", "-t", exactTarget(target), option)
}

// SendEnter submits a line in a pane on this client's server.
func (c Client) SendEnter(target string) error {
	return c.run("send-keys", "-t", exactTarget(target), "Enter")
}

// KillSession kills exactly one session on this client's server.
func (c Client) KillSession(name string) error {
	return c.run("kill-session", "-t", "="+NormalizeSessionName(name))
}

// SwitchOrAttach connects to exactly name using this client's server.
func (c Client) SwitchOrAttach(name string) error {
	name = NormalizeSessionName(name)
	verb := "attach"
	if os.Getenv("TMUX") != "" {
		verb = "switch-client"
	}
	cmd := c.command(verb, "-t", "="+name)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrNotInstalled
		}
		return err
	}
	return nil
}

func (c Client) run(args ...string) error {
	cmd := c.command(args...)
	cmd.Stdin = os.Stdin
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

func (c Client) output(args ...string) (string, error) {
	cmd := c.command(args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", ErrNotInstalled
		}
		message := strings.TrimSpace(errb.String())
		if message == "" {
			message = err.Error()
		}
		return "", errors.New(message)
	}
	return strings.TrimSpace(out.String()), nil
}
