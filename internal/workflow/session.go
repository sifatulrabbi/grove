package workflow

import (
	"fmt"
	"io"

	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

// SessionOptions describes an agent-neutral detached tmux session.
type SessionOptions struct {
	// Name, when non-empty, is the exact session name. This supports project
	// sessions whose naming is not the worktree <repo>-<title> convention.
	Name       string
	Prefix     string
	RepoName   string
	Title      string
	WorkingDir string
	Windows    []string
	Err        io.Writer
	Tmux       TmuxClient
}

// SessionResult reports whether session preparation was skipped, reused, or
// created. An empty Name means tmux was unavailable and setup was skipped.
type SessionResult struct {
	Name           string
	Created        bool
	WindowsCreated []string
}

// PrepareSession creates or reuses a detached tmux session and never attaches
// to it. This function intentionally knows nothing about any particular agent.
func PrepareSession(opts SessionOptions) (SessionResult, error) {
	errOut := opts.Err
	if errOut == nil {
		errOut = io.Discard
	}
	tmux := resolveTmux(opts.Tmux)
	if !tmux.Available() {
		fmt.Fprintln(errOut, "tmux not found; skipping session setup")
		return SessionResult{}, nil
	}

	session := opts.Name
	if session == "" {
		session = opts.Prefix + opts.RepoName
		if opts.Title != "" {
			session += "-" + opts.Title
		}
	}
	session = tmuxx.NormalizeSessionName(session)
	created := false
	desiredWindows := opts.Windows
	if len(desiredWindows) == 0 {
		desiredWindows = []string{"shell"}
	}
	windowsCreated := []string{}
	if tmux.SessionExists(session) {
		fmt.Fprintf(errOut, "tmux session %s already exists\n", session)
		existing, err := tmux.ListWindows(session)
		if err != nil {
			return SessionResult{}, err
		}
		present := make(map[string]struct{}, len(existing))
		for _, window := range existing {
			present[window] = struct{}{}
		}
		for _, window := range desiredWindows {
			if _, ok := present[window]; ok {
				continue
			}
			if err := tmux.CreateWindow(session, window, opts.WorkingDir); err != nil {
				return SessionResult{Name: session, WindowsCreated: windowsCreated}, fmt.Errorf("adding tmux window %s to %s: %v", window, session, err)
			}
			present[window] = struct{}{}
			windowsCreated = append(windowsCreated, window)
			fmt.Fprintf(errOut, "created tmux window %s:%s\n", session, window)
		}
	} else {
		if err := tmux.CreateSession(session, opts.WorkingDir, desiredWindows); err != nil {
			return SessionResult{}, err
		}
		fmt.Fprintf(errOut, "created tmux session %s\n", session)
		created = true
		windowsCreated = append(windowsCreated, desiredWindows...)
	}
	styleAttachHint(errOut, session)
	return SessionResult{Name: session, Created: created, WindowsCreated: windowsCreated}, nil
}

func styleAttachHint(errOut io.Writer, session string) {
	fmt.Fprintf(errOut, "tmux session ready: %s (tmux attach -t %s)\n", session, session)
}

// SessionStatus is an agent-neutral view of a session and one selected window.
type SessionStatus struct {
	Session       *string
	Active        bool
	WindowBusy    bool
	SessionColumn string
	WindowColumn  string
}

// SessionStatusFor probes the convention-derived session and one window. A
// missing/unprobeable window is idle, matching the legacy list behavior.
func SessionStatusFor(prefix, repoName, title, window string, tmuxAvailable bool) SessionStatus {
	return SessionStatusForWithTmux(prefix, repoName, title, window, tmuxAvailable, nil)
}

// SessionStatusForWithTmux is the injectable form used by workflow services.
func SessionStatusForWithTmux(prefix, repoName, title, window string, tmuxAvailable bool, client TmuxClient) SessionStatus {
	st := SessionStatus{SessionColumn: "-", WindowColumn: "-"}
	if !tmuxAvailable {
		return st
	}
	session := tmuxx.NormalizeSessionName(prefix + repoName + "-" + title)
	tmux := resolveTmux(client)
	if !tmux.SessionExists(session) {
		return st
	}
	st.Active = true
	st.Session = &session
	st.SessionColumn = session
	st.WindowColumn = "idle"
	target := session + ":" + window
	if paneCmd, err := tmux.PaneCurrentCommand(target); err == nil && !tmuxx.IsShell(paneCmd) {
		st.WindowBusy = true
		st.WindowColumn = "busy"
	}
	return st
}
