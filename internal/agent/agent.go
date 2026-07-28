// Package agent launches explicitly selected agent commands inside exact
// Grove tmux sessions. It contains no profile or default-agent behavior: the
// caller supplies the agent on every invocation.
package agent

import (
	"crypto/rand"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

const launchAckOption = "@grove_launch_ack"

// Options describes one explicit agent launch.
type Options struct {
	Agent      string
	Command    string
	Message    string
	Session    string
	WorkingDir string
	Err        io.Writer
}

// Result reports the exact tmux destination that received the launch line.
type Result struct {
	Agent         string `json:"agent"`
	Session       string `json:"session"`
	Window        string `json:"window"`
	WindowCreated bool   `json:"window_created"`
	Submitted     bool   `json:"submitted"`
}

// ValidateName restricts agent names to a single shell-safe token that is also
// a valid, predictable tmux window suffix. Shell aliases such as
// "claude-fable" remain supported because resolution happens in the target
// window's interactive shell.
func ValidateName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("invalid agent name %q: use letters, digits, and . _ - only", name)
	}
	return nil
}

// WindowName returns the dedicated window used by one agent command.
func WindowName(name string) string { return "agent-" + name }

// Launch creates or reuses the selected agent's dedicated window and submits
// one safely quoted command line. It refuses to type over a busy pane.
func Launch(opts Options) (Result, error) {
	if err := ValidateName(opts.Agent); err != nil {
		return Result{}, err
	}
	if opts.Command != "" && strings.TrimSpace(opts.Command) == "" {
		return Result{}, fmt.Errorf("launch command must not be blank")
	}
	if opts.Session == "" {
		return Result{}, fmt.Errorf("launch session must not be empty")
	}
	if opts.WorkingDir == "" {
		return Result{}, fmt.Errorf("launch working directory must not be empty")
	}
	if !tmuxx.Available() {
		return Result{}, fmt.Errorf("tmux is required to launch an agent")
	}
	if !tmuxx.SessionExists(opts.Session) {
		return Result{}, fmt.Errorf("tmux session %q does not exist", opts.Session)
	}

	errOut := opts.Err
	if errOut == nil {
		errOut = io.Discard
	}
	window := WindowName(opts.Agent)
	windows, err := tmuxx.ListWindows(opts.Session)
	if err != nil {
		return Result{}, err
	}
	created := !contains(windows, window)
	if created {
		if err := tmuxx.CreateWindow(opts.Session, window, opts.WorkingDir); err != nil {
			return Result{}, err
		}
	}

	target := opts.Session + ":" + window
	paneCommand, err := tmuxx.PaneCurrentCommand(target)
	if err != nil {
		return Result{}, err
	}
	if !tmuxx.IsShell(paneCommand) {
		return Result{}, fmt.Errorf("agent %q is already busy in %s (pane command %q)", opts.Agent, target, paneCommand)
	}

	ack, err := newLaunchAck()
	if err != nil {
		return Result{}, err
	}
	if err := tmuxx.ClearPaneOption(target, launchAckOption); err != nil {
		return Result{}, err
	}
	line := buildAcknowledgedLaunchLine(ack, buildLaunchLine(opts.Agent, opts.Command, opts.Message))
	if err := tmuxx.SendKeysLiteral(target, line); err != nil {
		return Result{}, err
	}
	if err := tmuxx.SendEnter(target); err != nil {
		return Result{}, err
	}
	const (
		startWait     = 2 * time.Second
		startInterval = 50 * time.Millisecond
	)
	deadline := time.Now().Add(startWait)
	for {
		got, err := tmuxx.PaneOption(target, launchAckOption)
		if err != nil {
			return Result{}, err
		}
		if got == ack {
			break
		}
		if time.Now().After(deadline) {
			return Result{}, fmt.Errorf("agent %q launch was not acknowledged in %s", opts.Agent, target)
		}
		time.Sleep(startInterval)
	}
	fmt.Fprintf(errOut, "launched %s in %s\n", opts.Agent, target)
	return Result{
		Agent: opts.Agent, Session: opts.Session, Window: window,
		WindowCreated: created, Submitted: true,
	}, nil
}

func newLaunchAck() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("create launch acknowledgement: %w", err)
	}
	return fmt.Sprintf("%x", value[:]), nil
}

func buildAcknowledgedLaunchLine(ack, launchLine string) string {
	return fmt.Sprintf("tmux set-option -p -t \"$TMUX_PANE\" %s %s && %s", launchAckOption, ack, launchLine)
}

func buildLaunchLine(agentName, command, message string) string {
	if command != "" {
		if message == "" {
			return command
		}
		return command + " " + tmuxx.ShellSingleQuote(message)
	}

	quotedName := tmuxx.ShellSingleQuote(agentName)
	if message == "" {
		return fmt.Sprintf("if command -v %s >/dev/null 2>&1; then %s; else printf 'grove: agent %%s not found\\n' %s; fi",
			agentName, agentName, quotedName)
	}
	quotedMessage := tmuxx.ShellSingleQuote(message)
	return fmt.Sprintf("if command -v %s >/dev/null 2>&1; then %s %s; else printf 'grove: agent %%s not found\\n' %s; fi",
		agentName, agentName, quotedMessage, quotedName)
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
