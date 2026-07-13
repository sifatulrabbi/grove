// Package ghx wraps the GitHub CLI for the intentionally small remote-
// bootstrap surface used by grove publish.
package ghx

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Available reports whether gh is installed on PATH.
func Available() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// AuthStatus verifies that gh has an authenticated account available.
func AuthStatus() error {
	cmd := exec.Command("gh", "auth", "status")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("gh is not installed")
		}
		message := strings.TrimSpace(errb.String())
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("gh is not authenticated: %s", message)
	}
	return nil
}

// RepoCreate creates a GitHub repository from sourceDir, adds origin, pushes,
// and returns the URL printed by gh.
func RepoCreate(sourceDir, target, visibility string) (string, error) {
	cmd := exec.Command("gh", "repo", "create", target, "--"+visibility, "--source", ".", "--remote", "origin", "--push")
	cmd.Dir = sourceDir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("gh is not installed")
		}
		message := strings.TrimSpace(errb.String())
		if message == "" {
			message = err.Error()
		}
		return "", errors.New(message)
	}
	return strings.TrimSpace(out.String()), nil
}
