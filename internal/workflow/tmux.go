package workflow

import "github.com/sifatulrabbi/grove/internal/tmuxx"

// TmuxClient is the tmux capability required by workflow operations. It is
// owned by this consumer rather than by the tmux adapter so workflows can be
// composed with one explicitly configured real tmux server.
type TmuxClient interface {
	Available() bool
	SessionExists(string) bool
	CreateSession(string, string, []string) error
	CreateWindow(string, string, string) error
	ListWindows(string) ([]string, error)
	PaneCurrentCommand(string) (string, error)
	CapturePane(string) (string, error)
	SendKeysLiteral(string, string) error
	ClearPaneOption(string, string) error
	PaneOption(string, string) (string, error)
	SendEnter(string) error
	KillSession(string) error
}

func resolveTmux(client TmuxClient) TmuxClient {
	if client == nil {
		return tmuxx.DefaultClient()
	}
	return client
}
