// Package gitx wraps the git binary via os/exec. It never uses go-git or
// libgit2 so behaviour matches the user's git exactly.
package gitx

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var errGitMissing = errors.New("git is not installed")

// run executes a git command with the given working directory (empty for the
// process cwd) and returns trimmed stdout. On failure it returns git's stderr
// message as a plain error.
func run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errGitMissing
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// RepoRoot resolves the top-level directory of the git repository containing
// the current working directory.
func RepoRoot() (string, error) {
	out, err := run("", "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return "", errors.New("not inside a git repository")
		}
		return "", err
	}
	return out, nil
}

// Init initialises a new git repository in dir.
func Init(dir string) error {
	_, err := run(dir, "init")
	return err
}

// BranchExists reports whether a local branch of the given name exists.
func BranchExists(root, branch string) (bool, error) {
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	cmd.Dir = root
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return false, errGitMissing
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		// Non-zero exit means the ref was not found.
		return false, nil
	}
	return false, err
}

// WorktreeList returns the paths of all worktrees registered for the repo.
func WorktreeList(root string) ([]string, error) {
	out, err := run(root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			paths = append(paths, strings.TrimSpace(p))
		}
	}
	return paths, nil
}

// IsRegisteredWorktree reports whether dir is already registered as a worktree
// of the repo, so worktree creation can be skipped idempotently.
func IsRegisteredWorktree(root, dir string) (bool, error) {
	paths, err := WorktreeList(root)
	if err != nil {
		return false, err
	}
	target := canonical(dir)
	for _, p := range paths {
		if canonical(p) == target {
			return true, nil
		}
	}
	return false, nil
}

// AddWorktree adds a worktree at dir. When createBranch is true a new branch is
// created from HEAD; otherwise the existing branch is checked out there.
func AddWorktree(root, dir, branch string, createBranch bool) error {
	args := []string{"worktree", "add"}
	if createBranch {
		args = append(args, dir, "-b", branch)
	} else {
		args = append(args, dir, branch)
	}
	_, err := run(root, args...)
	return err
}

// canonical resolves symlinks when possible so path comparisons are reliable;
// it falls back to a lexical clean when the path does not yet exist.
func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

var slugRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidateSlug ensures a worktree title is a safe single path/branch segment:
// no spaces, no path separators, no leading dot/dash, and no "..".
func ValidateSlug(s string) error {
	if s == "" {
		return errors.New("title must not be empty")
	}
	if !slugRe.MatchString(s) {
		return errors.New("invalid title " + quote(s) + ": use only letters, digits, '-', '_' and '.' (no spaces or '/')")
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, ".") {
		return errors.New("invalid title " + quote(s) + ": must not start with '-' or '.'")
	}
	if strings.Contains(s, "..") {
		return errors.New("invalid title " + quote(s) + ": must not contain '..'")
	}
	return nil
}

func quote(s string) string { return "\"" + s + "\"" }
