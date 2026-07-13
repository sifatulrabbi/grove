package tmuxx

// CreateWindow adds one shell window to an existing session. The session is
// targeted exactly, and the new shell starts in cwd.
func CreateWindow(session, name, cwd string) error {
	return tmux("new-window", "-t", "="+NormalizeSessionName(session), "-n", name, "-c", cwd)
}
