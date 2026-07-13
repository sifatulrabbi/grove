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
}

// SessionResult reports whether session preparation was skipped, reused, or
// created. An empty Name means tmux was unavailable and setup was skipped.
type SessionResult struct {
	Name    string
	Created bool
}

// PrepareSession creates or reuses a detached tmux session and never attaches
// to it. This function intentionally knows nothing about any particular agent.
func PrepareSession(opts SessionOptions) (SessionResult, error) {
	errOut := opts.Err
	if errOut == nil {
		errOut = io.Discard
	}
	if !tmuxx.Available() {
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
	if tmuxx.SessionExists(session) {
		fmt.Fprintf(errOut, "tmux session %s already exists\n", session)
	} else {
		if err := tmuxx.CreateSession(session, opts.WorkingDir, opts.Windows); err != nil {
			return SessionResult{}, err
		}
		fmt.Fprintf(errOut, "created tmux session %s\n", session)
		created = true
	}
	styleAttachHint(errOut, session)
	return SessionResult{Name: session, Created: created}, nil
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
	st := SessionStatus{SessionColumn: "-", WindowColumn: "-"}
	if !tmuxAvailable {
		return st
	}
	session := tmuxx.NormalizeSessionName(prefix + repoName + "-" + title)
	if !tmuxx.SessionExists(session) {
		return st
	}
	st.Active = true
	st.Session = &session
	st.SessionColumn = session
	st.WindowColumn = "idle"
	target := session + ":" + window
	if paneCmd, err := tmuxx.PaneCurrentCommand(target); err == nil && !tmuxx.IsShell(paneCmd) {
		st.WindowBusy = true
		st.WindowColumn = "busy"
	}
	return st
}
