// Package gitx wraps the git binary via os/exec. It never uses go-git or
// libgit2 so behaviour matches the user's git exactly.
package gitx

import (
	"bytes"
	"errors"
	"os"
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

// GitCommonDir resolves the git directory shared by all worktrees of the
// repository containing dir, via `git rev-parse --git-common-dir`. When dir is
// empty the command runs in (and any relative result is resolved against) the
// process's current working directory. Unlike assuming <root>/.git, this is
// correct even when dir is itself inside a worktree checkout, where .git is a
// file (a gitdir pointer) rather than a directory: it always resolves to the
// main repository's git directory.
func GitCommonDir(dir string) (string, error) {
	out, err := run(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(out) {
		return filepath.Clean(out), nil
	}
	// git prints a relative common dir relative to its working directory, so
	// resolve it there: dir, or the process cwd when dir is empty.
	base := dir
	if base == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		base = wd
	}
	return filepath.Join(base, out), nil
}

// MainRepoRoot resolves the top-level directory of the MAIN repository,
// regardless of whether grove runs in the main checkout, one of its
// subdirectories, or inside a linked worktree. Whereas RepoRoot
// (git rev-parse --show-toplevel) returns the *current* worktree's toplevel --
// which inside a linked worktree is that worktree itself, not the main repo --
// MainRepoRoot always resolves to the main repository. Worktree placement,
// naming, and listing key off this so grove behaves identically no matter
// where it is invoked from.
//
// It derives the root from the git common dir (git rev-parse --git-common-dir),
// which points at the main repository's git directory, and takes its parent.
// This assumes the conventional layout where the git dir is <root>/.git. A repo
// created with `git init --separate-git-dir=<elsewhere>` keeps its common dir
// outside the working tree, so filepath.Dir would not yield the working-tree
// root there -- an accepted limitation for this personal tool, whose contract
// is the standard layout.
func MainRepoRoot() (string, error) {
	commonDir, err := GitCommonDir("")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return "", errors.New("not inside a git repository")
		}
		return "", err
	}
	// GitCommonDir returns a cleaned path, so Dir gives the parent directly
	// even when the common dir came from a relative "../../.git" in a subdir.
	return filepath.Dir(commonDir), nil
}

// EnsureExcluded appends pattern as its own line to the repository's local
// exclude file (<git-common-dir>/info/exclude) if it is not already present
// there, comparing line-wise after trimming whitespace so it is never
// duplicated across repeated calls. The file (and its parent "info"
// directory) is created if absent. This only ever touches the local,
// untracked exclude file -- it never reads or writes the repo's tracked
// .gitignore.
func EnsureExcluded(root, pattern string) error {
	gitDir, err := GitCommonDir(root)
	if err != nil {
		return err
	}
	excludePath := filepath.Join(gitDir, "info", "exclude")

	existing, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	line := pattern + "\n"
	if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
		line = "\n" + line
	}
	_, err = f.WriteString(line)
	return err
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

// WorktreeInfo describes one grove-managed worktree: its title (the directory
// basename under .worktrees/ with the "<repo>-" prefix stripped, falling back
// to the full basename for dirs that predate the prefix scheme), branch
// (without the refs/heads/ prefix), and absolute path.
type WorktreeInfo struct {
	Title  string
	Branch string
	Path   string
}

// ListManagedWorktrees returns the grove-managed worktrees registered for the
// repository at root: those whose path lies under <root>/.worktrees/, parsed
// from `git worktree list --porcelain`. The repo's own primary working tree
// (whose path is root itself, not under .worktrees/) is excluded, as is any
// worktree in a detached-HEAD state (grove always creates worktrees on a
// branch, so a detached entry could not be one of grove's).
func ListManagedWorktrees(root string) ([]WorktreeInfo, error) {
	out, err := run(root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}

	managedRoot := filepath.Clean(filepath.Join(root, ".worktrees")) + string(filepath.Separator)
	repoName := filepath.Base(root)

	var result []WorktreeInfo
	var path, branch string
	flush := func() {
		defer func() { path, branch = "", "" }()
		if path == "" || branch == "" {
			return
		}
		if !strings.HasPrefix(path+string(filepath.Separator), managedRoot) {
			return
		}
		result = append(result, WorktreeInfo{
			// TrimPrefix leaves the basename unchanged when it does not start
			// with "<repo>-", which is the required fallback for old-style
			// un-prefixed dirs created before the prefix scheme.
			Title:  strings.TrimPrefix(filepath.Base(path), repoName+"-"),
			Branch: branch,
			Path:   path,
		})
	}

	// Porcelain output is a series of blocks separated by blank lines, each
	// starting with a "worktree <path>" line; "branch refs/heads/<name>" is
	// present for worktrees on a branch and absent for detached/bare ones.
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			path = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		case strings.HasPrefix(line, "branch "):
			b := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			branch = strings.TrimPrefix(b, "refs/heads/")
		case line == "":
			flush()
		}
	}
	flush()
	return result, nil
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

// WorktreeBranch returns the branch (without the refs/heads/ prefix) actually
// checked out in the worktree registered at dir, parsed from
// `git worktree list --porcelain`. It returns "" (with no error) when dir is
// not a registered worktree or is in a detached-HEAD state (no branch line),
// so callers can fall back to a convention-derived name. This is what lets
// `--rm` delete the worktree's REAL branch even when the user re-branched it,
// rather than blindly deleting branch_prefix+title.
func WorktreeBranch(root, dir string) (string, error) {
	out, err := run(root, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	target := canonical(dir)
	var path, branch, result string
	flush := func() {
		if path != "" && branch != "" && canonical(path) == target {
			result = branch
		}
		path, branch = "", ""
	}
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			path = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		case strings.HasPrefix(line, "branch "):
			b := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			branch = strings.TrimPrefix(b, "refs/heads/")
		case line == "":
			flush()
		}
	}
	flush()
	return result, nil
}

// RemoveWorktree removes the worktree registered at dir via
// `git worktree remove`, run from root. Without force, git refuses to remove a
// worktree with uncommitted or untracked changes; that refusal is surfaced to
// the caller unchanged. With force it maps to `git worktree remove --force`,
// which removes the worktree regardless of its dirty state.
func RemoveWorktree(root, dir string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, dir)
	_, err := run(root, args...)
	return err
}

// DeleteBranch deletes the local branch, run from root. Without force it uses
// `git branch -d`, which refuses to delete a branch that is not fully merged
// (or is checked out elsewhere); with force it uses `git branch -D`, deleting
// regardless of merge state. git's own error (e.g. "not fully merged") is
// returned unchanged so the caller can report it.
func DeleteBranch(root, branch string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := run(root, "branch", flag, branch)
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
