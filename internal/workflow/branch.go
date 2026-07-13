package workflow

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/sifatulrabbi/grove/internal/gitx"
)

type ActionableError struct {
	Code              string   `json:"code"`
	Message           string   `json:"message"`
	Candidates        []string `json:"candidates,omitempty"`
	SuggestedCommands []string `json:"suggested_commands,omitempty"`
}

func (e *ActionableError) Error() string { return e.Message }

type branchSelection struct {
	Branch          string
	Remote          string
	SourceRef       string
	Commit          string
	CreateTracking  bool
	FastForwarded   bool
	FetchedUpstream bool
}

func normalizeBranchRequest(root, requested string) (branch, remote string, remoteQualified bool, err error) {
	remotes, err := gitx.Remotes(root)
	if err != nil {
		return "", "", false, err
	}
	for _, candidate := range remotes {
		if strings.HasPrefix(requested, candidate+"/") {
			branch = strings.TrimPrefix(requested, candidate+"/")
			if err := gitx.ValidateBranchName(root, branch); err != nil {
				return "", "", false, err
			}
			return branch, candidate, true, nil
		}
	}
	if err := gitx.ValidateBranchName(root, requested); err != nil {
		return "", "", false, err
	}
	return requested, "", false, nil
}

func inspectExplicitBranch(root, requested, task string) (branch, remote string, remoteQualified, localExists bool, err error) {
	branch, remote, remoteQualified, err = normalizeBranchRequest(root, requested)
	if err != nil {
		return "", "", false, false, err
	}
	localExists, err = gitx.BranchExists(root, branch)
	if err != nil {
		return "", "", false, false, err
	}
	if checkedOut, err := gitx.BranchCheckedOutAt(root, branch); err != nil {
		return "", "", false, false, err
	} else if checkedOut != "" {
		return "", "", false, false, &ActionableError{
			Code: "branch_checked_out", Message: fmt.Sprintf("branch %s is already checked out at %s", branch, checkedOut),
			Candidates: []string{checkedOut},
		}
	}

	remotes, err := gitx.Remotes(root)
	if err != nil {
		return "", "", false, false, err
	}
	if remote == "" && localExists {
		remote, err = gitx.UpstreamRemote(root, branch)
		if err != nil {
			return "", "", false, false, err
		}
	}
	if remote == "" {
		for _, candidate := range remotes {
			if candidate == "origin" {
				remote = candidate
				break
			}
		}
	}
	if remote == "" && len(remotes) == 1 {
		remote = remotes[0]
	}
	if remote == "" && len(remotes) > 1 && !localExists {
		candidates := make([]string, 0, len(remotes))
		commands := make([]string, 0, len(remotes))
		for _, candidate := range remotes {
			qualified := candidate + "/" + branch
			candidates = append(candidates, qualified)
			commands = append(commands, fmt.Sprintf("grove work on %s --branch %s", task, qualified))
		}
		sort.Strings(candidates)
		sort.Strings(commands)
		return "", "", false, false, &ActionableError{
			Code: "remote_ambiguous", Message: fmt.Sprintf("branch %s has no unambiguous upstream remote", branch),
			Candidates: candidates, SuggestedCommands: commands,
		}
	}
	return branch, remote, remoteQualified, localExists, nil
}

func resolveExplicitBranch(root, requested, task string) (branchSelection, error) {
	branch, remote, remoteQualified, localExists, err := inspectExplicitBranch(root, requested, task)
	if err != nil {
		return branchSelection{}, err
	}
	if remote == "" {
		if localExists {
			oid, err := gitx.RefOID(root, "refs/heads/"+branch)
			if err != nil {
				return branchSelection{}, err
			}
			return branchSelection{Branch: branch, Commit: oid}, nil
		}
		return branchSelection{}, branchNotFoundError(task, requested, nil)
	}

	remoteRef, fetchErr := gitx.FetchRemoteBranch(root, remote, branch)
	if fetchErr != nil {
		var notFound *gitx.RemoteBranchNotFoundError
		if errors.As(fetchErr, &notFound) {
			if localExists && !remoteQualified {
				oid, err := gitx.RefOID(root, "refs/heads/"+branch)
				if err != nil {
					return branchSelection{}, err
				}
				return branchSelection{Branch: branch, Remote: remote, Commit: oid}, nil
			}
			return branchSelection{}, branchNotFoundError(task, requested, []string{remote + "/" + branch})
		}
		return branchSelection{}, fetchErr
	}
	remoteOID, err := gitx.RefOID(root, remoteRef)
	if err != nil {
		return branchSelection{}, err
	}
	selection := branchSelection{
		Branch: branch, Remote: remote, SourceRef: remote + "/" + branch,
		Commit: remoteOID, CreateTracking: !localExists, FetchedUpstream: true,
	}
	if !localExists {
		return selection, nil
	}
	localRef := "refs/heads/" + branch
	localOID, err := gitx.RefOID(root, localRef)
	if err != nil {
		return branchSelection{}, err
	}
	if localOID == remoteOID {
		return selection, nil
	}
	behind, err := gitx.IsAncestor(root, localRef, remoteRef)
	if err != nil {
		return branchSelection{}, err
	}
	if behind {
		if err := gitx.UpdateBranch(root, branch, remoteRef); err != nil {
			return branchSelection{}, err
		}
		selection.FastForwarded = true
		return selection, nil
	}
	localSummary, _ := gitx.CommitSummary(root, localRef)
	remoteSummary, _ := gitx.CommitSummary(root, remoteRef)
	return branchSelection{}, &ActionableError{
		Code:       "branch_not_fast_forward",
		Message:    fmt.Sprintf("local branch %s is ahead of or diverged from fetched %s; Grove will not rewrite it", branch, selection.SourceRef),
		Candidates: []string{"local: " + localSummary, "upstream: " + remoteSummary},
	}
}

func planExplicitBranch(root, requested, task string) (branchSelection, error) {
	branch, remote, remoteQualified, localExists, err := inspectExplicitBranch(root, requested, task)
	if err != nil {
		return branchSelection{}, err
	}
	if remote == "" {
		if !localExists {
			return branchSelection{}, branchNotFoundError(task, requested, nil)
		}
		oid, err := gitx.RefOID(root, "refs/heads/"+branch)
		if err != nil {
			return branchSelection{}, err
		}
		return branchSelection{Branch: branch, Commit: oid}, nil
	}
	remoteOID, queryErr := gitx.RemoteBranchOID(root, remote, branch)
	if queryErr != nil {
		var notFound *gitx.RemoteBranchNotFoundError
		if errors.As(queryErr, &notFound) {
			if localExists && !remoteQualified {
				oid, err := gitx.RefOID(root, "refs/heads/"+branch)
				if err != nil {
					return branchSelection{}, err
				}
				return branchSelection{Branch: branch, Remote: remote, Commit: oid}, nil
			}
			return branchSelection{}, branchNotFoundError(task, requested, []string{remote + "/" + branch})
		}
		return branchSelection{}, queryErr
	}
	selection := branchSelection{
		Branch: branch, Remote: remote, SourceRef: remote + "/" + branch,
		Commit: remoteOID, CreateTracking: !localExists, FetchedUpstream: true,
	}
	if !localExists {
		return selection, nil
	}
	localRef := "refs/heads/" + branch
	localOID, err := gitx.RefOID(root, localRef)
	if err != nil {
		return branchSelection{}, err
	}
	if localOID == remoteOID {
		return selection, nil
	}
	behind, err := gitx.IsAncestor(root, localOID, remoteOID)
	if err != nil {
		return branchSelection{}, err
	}
	if behind {
		selection.FastForwarded = true
		return selection, nil
	}
	return branchSelection{}, &ActionableError{
		Code:       "branch_not_fast_forward",
		Message:    fmt.Sprintf("local branch %s is ahead of or diverged from upstream %s; Grove will not rewrite it", branch, selection.SourceRef),
		Candidates: []string{"local: " + localOID, "upstream: " + remoteOID},
	}
}

func branchNotFoundError(task, requested string, candidates []string) error {
	return &ActionableError{
		Code:              "branch_not_found",
		Message:           fmt.Sprintf("branch %s does not exist locally or on the selected upstream; --branch adopts existing branches and never creates one", requested),
		Candidates:        candidates,
		SuggestedCommands: []string{fmt.Sprintf("grove work on %s", task)},
	}
}

func branchCollisionError(task string, candidates []string) error {
	commands := make([]string, 0, len(candidates)+1)
	for _, candidate := range candidates {
		commands = append(commands, fmt.Sprintf("grove work on %s --branch %s", task, candidate))
	}
	commands = append(commands, fmt.Sprintf("grove work on %s --force-new-branch", task))
	return &ActionableError{
		Code:       "branch_leaf_collision",
		Message:    fmt.Sprintf("task %s matches existing branches; choose one explicitly or force a new conventional branch", task),
		Candidates: candidates, SuggestedCommands: commands,
	}
}
