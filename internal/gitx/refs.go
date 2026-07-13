package gitx

import (
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

type RemoteBranchNotFoundError struct {
	Remote string
	Branch string
}

func (e *RemoteBranchNotFoundError) Error() string {
	return fmt.Sprintf("branch %s was not found on remote %s", e.Branch, e.Remote)
}

func ValidateBranchName(root, branch string) error {
	if strings.TrimSpace(branch) == "" {
		return errors.New("branch must not be empty")
	}
	if _, err := run(root, "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("invalid branch %q: %v", branch, err)
	}
	return nil
}

func Remotes(root string) ([]string, error) {
	out, err := run(root, "remote")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	remotes := strings.Split(out, "\n")
	sort.Slice(remotes, func(i, j int) bool {
		if len(remotes[i]) == len(remotes[j]) {
			return remotes[i] < remotes[j]
		}
		return len(remotes[i]) > len(remotes[j])
	})
	return remotes, nil
}

func UpstreamRemote(root, branch string) (string, error) {
	out, err := run(root, "for-each-ref", "--format=%(upstream:remotename)", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func FetchRemoteBranch(root, remote, branch string) (string, error) {
	remoteRef := "refs/remotes/" + remote + "/" + branch
	refspec := "+refs/heads/" + branch + ":" + remoteRef
	if _, err := run(root, "fetch", "--no-tags", remote, refspec); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "couldn't find remote ref") || strings.Contains(msg, "could not find remote ref") {
			return "", &RemoteBranchNotFoundError{Remote: remote, Branch: branch}
		}
		return "", fmt.Errorf("fetching %s from %s: %v", branch, remote, err)
	}
	return remoteRef, nil
}

// RemoteBranchOID queries one exact upstream branch without updating local
// refs, making it suitable for dry-run planning.
func RemoteBranchOID(root, remote, branch string) (string, error) {
	cmd := exec.Command("git", "ls-remote", "--exit-code", "--heads", remote, "refs/heads/"+branch)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errGitMissing
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 2 {
			return "", &RemoteBranchNotFoundError{Remote: remote, Branch: branch}
		}
		message := ""
		if exitErr != nil {
			message = strings.TrimSpace(string(exitErr.Stderr))
		}
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("querying %s on %s: %s", branch, remote, message)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 {
		return "", &RemoteBranchNotFoundError{Remote: remote, Branch: branch}
	}
	return fields[0], nil
}

func BranchCheckedOutAt(root, branch string) (string, error) {
	out, err := run(root, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	var path string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		case strings.TrimSpace(line) == "branch refs/heads/"+branch:
			return path, nil
		}
	}
	return "", nil
}

func RefOID(root, ref string) (string, error) {
	return run(root, "rev-parse", "--verify", ref+"^{commit}")
}

func IsAncestor(root, ancestor, descendant string) (bool, error) {
	cmd := exec.Command("git", "merge-base", "--is-ancestor", ancestor, descendant)
	cmd.Dir = root
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return false, errGitMissing
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

func UpdateBranch(root, branch, startPoint string) error {
	_, err := run(root, "branch", "-f", branch, startPoint)
	return err
}

func AddTrackingWorktree(root, dir, branch, remoteRef string) error {
	_, err := run(root, "worktree", "add", "--track", "-b", branch, dir, remoteRef)
	return err
}

func CommitSummary(root, ref string) (string, error) {
	return run(root, "show", "-s", "--format=%h %s", ref)
}

func BranchesWithLeaf(root, leaf string) ([]string, error) {
	out, err := run(root, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	var result []string
	for _, ref := range strings.Split(out, "\n") {
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasSuffix(ref, "/HEAD") {
			continue
		}
		short := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/")
		if short == leaf || strings.HasSuffix(short, "/"+leaf) {
			result = append(result, short)
		}
	}
	sort.Strings(result)
	return result, nil
}
