package gitx

import (
	"errors"
	"os/exec"
	"strings"
)

// HasCommits reports whether HEAD resolves to a commit in dir.
func HasCommits(dir string) (bool, error) {
	cmd := exec.Command("git", "rev-parse", "--verify", "HEAD")
	cmd.Dir = dir
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return false, errGitMissing
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return false, nil
	}
	return false, err
}

// RemoteURL returns a remote's URL and whether that remote exists.
func RemoteURL(dir, name string) (string, bool, error) {
	cmd := exec.Command("git", "remote", "get-url", name)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out)), true, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return "", false, errGitMissing
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return "", false, nil
	}
	return "", false, err
}

// AddAllAndCommit stages the new repository's contents and creates its first
// commit. Callers must use this only after confirming the repository has no
// commits, so Grove never stages changes in an established history.
func AddAllAndCommit(dir, message string) error {
	if _, err := run(dir, "add", "-A"); err != nil {
		return err
	}
	_, err := run(dir, "commit", "-m", message)
	return err
}
