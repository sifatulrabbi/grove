package workflow

import (
	"fmt"
	"strings"
	"time"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

const (
	trustPromptMarker = "Yes, I trust this folder"
	claudeInputMarker = "❯ "
)

var claudeReadyMarkers = []string{
	"esc to interrupt",
	"? for shortcuts",
}

func substituteKickoff(msg, title, branch, path string) string {
	return strings.NewReplacer(
		"{title}", title,
		"{branch}", branch,
		"{path}", path,
	).Replace(msg)
}

func buildClaudeLaunchLine(command, fallback, msg string) string {
	q := tmuxx.ShellSingleQuote(msg)
	return fmt.Sprintf("if command -v %s >/dev/null 2>&1; then %s %s; else %s %s; fi",
		command, command, q, fallback, q)
}

// LaunchLegacyClaude implements the deprecated --open-claude behavior,
// including its fallback executable and exact folder-trust prompt handling.
// New agent launching should use the agent-neutral launch workflow instead.
func (e *Engine) LaunchLegacyClaude(cfg config.Config, session, title, branch, path string) (launched, trustAccepted bool, err error) {
	tmux := resolveTmux(e.Tmux)
	windows, err := tmux.ListWindows(session)
	if err != nil {
		return false, false, err
	}
	windowName := cfg.ClaudeWindow
	found := false
	for _, w := range windows {
		if w == windowName {
			found = true
			break
		}
	}
	if !found {
		if len(windows) == 0 {
			fmt.Fprintf(e.Err, "no windows in session %s; skipping claude launch\n", session)
			return false, false, nil
		}
		last := windows[len(windows)-1]
		fmt.Fprintf(e.Err, "claude window %q not found in %s; using last window %q\n", windowName, session, last)
		windowName = last
	}
	target := session + ":" + windowName

	paneCmd, err := tmux.PaneCurrentCommand(target)
	if err != nil {
		return false, false, err
	}
	if !tmuxx.IsShell(paneCmd) {
		fmt.Fprintf(e.Err, "claude already running in %s (pane command %q); not relaunching\n", target, paneCmd)
		return false, false, nil
	}

	msg := substituteKickoff(cfg.KickoffMessage, title, branch, path)
	line := buildClaudeLaunchLine(cfg.ClaudeCommand, cfg.ClaudeFallback, msg)
	if err := tmux.SendKeysLiteral(target, line); err != nil {
		return false, false, err
	}
	if err := tmux.SendEnter(target); err != nil {
		return false, false, err
	}
	fmt.Fprintf(e.Err, "launched claude in %s\n", target)
	return true, e.watchTrustPrompt(cfg, target, msg), nil
}

func (e *Engine) pollInterval() time.Duration {
	if e.TrustPollInterval > 0 {
		return time.Duration(e.TrustPollInterval)
	}
	return 400 * time.Millisecond
}

func (e *Engine) watchTrustPrompt(cfg config.Config, target, kickoff string) bool {
	tmux := resolveTmux(e.Tmux)
	if cfg.TrustPromptWait <= 0 {
		return false
	}
	timeout := time.Duration(cfg.TrustPromptWait) * time.Second
	if e.TrustPollTimeoutOverride > 0 {
		timeout = time.Duration(e.TrustPollTimeoutOverride)
	}
	interval := e.pollInterval()
	deadline := time.Now().Add(timeout)
	for {
		pane, err := tmux.CapturePane(target)
		if err != nil {
			fmt.Fprintf(e.Err, "could not read %s to check for the folder-trust prompt: %v\n", target, err)
			return false
		}
		switch {
		case strings.Contains(pane, trustPromptMarker):
			if err := tmux.SendEnter(target); err != nil {
				fmt.Fprintf(e.Err, "found the folder-trust prompt in %s but could not accept it: %v\n", target, err)
				return false
			}
			fmt.Fprintln(e.Err, "accepted claude folder-trust prompt")
			e.confirmTrustDismissed(tmux, target, interval)
			return true
		case claudeSeemsReady(pane, kickoff):
			return false
		}
		if time.Now().After(deadline) {
			fmt.Fprintf(e.Err, "could not determine claude's folder-trust state in %s within %ds; leaving it to you (the kickoff still submits once trust is accepted)\n", target, cfg.TrustPromptWait)
			return false
		}
		time.Sleep(interval)
	}
}

func (e *Engine) confirmTrustDismissed(tmux TmuxClient, target string, interval time.Duration) {
	deadline := time.Now().Add(interval * 5)
	for time.Now().Before(deadline) {
		time.Sleep(interval)
		pane, err := tmux.CapturePane(target)
		if err != nil || !strings.Contains(pane, trustPromptMarker) {
			return
		}
	}
}

func claudeSeemsReady(pane, kickoff string) bool {
	if m := kickoffEchoMarker(kickoff); m != "" && strings.Contains(pane, m) {
		return true
	}
	for _, m := range claudeReadyMarkers {
		if strings.Contains(pane, m) {
			return true
		}
	}
	return false
}

func kickoffEchoMarker(kickoff string) string {
	k := strings.TrimSpace(kickoff)
	const minLen, maxLen = 8, 28
	if len(k) < minLen {
		return ""
	}
	if len(k) > maxLen {
		k = k[:maxLen]
	}
	return claudeInputMarker + k
}
