package workflow

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/sifatulrabbi/grove/internal/fsx"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

type WorktreePlan struct {
	Path              string            `json:"path"`
	Action            string            `json:"action"`
	Branch            string            `json:"branch"`
	BranchDisposition BranchDisposition `json:"branch_disposition"`
	SourceRef         string            `json:"source_ref,omitempty"`
	Commit            string            `json:"commit,omitempty"`
	WouldFetch        bool              `json:"would_fetch"`
	WouldFastForward  bool              `json:"would_fast_forward"`
	CopyFiles         []string          `json:"copy_files"`
	CreateDirs        []string          `json:"create_dirs"`
	HandoffSeeded     bool              `json:"handoff_would_be_seeded"`
	Session           string            `json:"session"`
	Windows           []string          `json:"windows"`
}

// PlanWorktree computes the same branch and workspace intent as CreateWorktree
// without updating refs, creating files, or contacting tmux. An exact
// ls-remote query may contact the selected Git remote but does not mutate it.
func (e *Engine) PlanWorktree(settings WorktreeSettings, opts CreateWorktreeOptions) (WorktreePlan, error) {
	if err := gitx.ValidateSlug(opts.Title); err != nil {
		return WorktreePlan{}, err
	}
	root, err := gitx.MainRepoRoot()
	if err != nil {
		return WorktreePlan{}, err
	}
	copySrc, err := gitx.RepoRoot()
	if err != nil {
		return WorktreePlan{}, err
	}
	repoName := filepath.Base(root)
	worktreeDir := filepath.Join(root, ".worktrees", repoName+"-"+opts.Title)
	branch := settings.BranchPrefix + opts.Title
	registered, err := gitx.IsRegisteredWorktree(root, worktreeDir)
	if err != nil {
		return WorktreePlan{}, err
	}
	disposition := BranchUnknown
	selection := branchSelection{}
	action := "create"
	if registered {
		action = "reuse"
		actual, err := gitx.WorktreeBranch(root, worktreeDir)
		if err != nil {
			return WorktreePlan{}, err
		}
		if opts.Branch != "" {
			requested, _, _, err := normalizeBranchRequest(root, opts.Branch)
			if err != nil {
				return WorktreePlan{}, err
			}
			if actual != requested {
				return WorktreePlan{}, &ActionableError{
					Code: "worktree_branch_mismatch", Message: fmt.Sprintf("worktree %s already uses branch %s, not requested branch %s", worktreeDir, actual, requested),
					Candidates: []string{actual, requested},
				}
			}
		}
		branch = actual
		if p, ok, err := readWorktreeProvenance(root, worktreeDir); err == nil && ok {
			disposition = p.Disposition
		} else if err != nil {
			return WorktreePlan{}, err
		}
	} else if opts.Branch != "" {
		selection, err = planExplicitBranch(root, opts.Branch, opts.Title)
		if err != nil {
			return WorktreePlan{}, err
		}
		branch = selection.Branch
		disposition = BranchAdopted
	} else {
		exists, err := gitx.BranchExists(root, branch)
		if err != nil {
			return WorktreePlan{}, err
		}
		if !exists && opts.GuardCollisions && !opts.ForceNewBranch {
			candidates, err := gitx.BranchesWithLeaf(root, opts.Title)
			if err != nil {
				return WorktreePlan{}, err
			}
			if len(candidates) > 0 {
				return WorktreePlan{}, branchCollisionError(opts.Title, candidates)
			}
		}
		if exists {
			disposition = BranchAdopted
			selection.Commit, err = gitx.RefOID(root, "refs/heads/"+branch)
		} else {
			disposition = BranchCreated
			selection.Commit, err = gitx.RefOID(copySrc, "HEAD")
		}
		if err != nil {
			return WorktreePlan{}, err
		}
	}

	skipDirs := append([]string{".git", "node_modules", ".worktrees"}, settings.CreateDirs...)
	matches, err := fsx.ListMatching(copySrc, settings.CopyPatterns, skipDirs)
	if err != nil {
		return WorktreePlan{}, err
	}
	copyFiles := make([]string, 0, len(matches))
	for _, rel := range matches {
		if _, err := os.Stat(filepath.Join(worktreeDir, rel)); os.IsNotExist(err) {
			copyFiles = append(copyFiles, rel)
		} else if err != nil {
			return WorktreePlan{}, err
		}
	}
	handoffSeeded := opts.GoalGiven
	if _, err := os.Stat(filepath.Join(worktreeDir, ".planning", "HANDOFF.md")); err == nil {
		handoffSeeded = false
	} else if err != nil && !os.IsNotExist(err) {
		return WorktreePlan{}, err
	}
	windows := append([]string{}, settings.TmuxWindows...)
	if len(windows) == 0 {
		windows = []string{"shell"}
	}
	return WorktreePlan{
		Path: worktreeDir, Action: action, Branch: branch, BranchDisposition: disposition,
		SourceRef: selection.SourceRef, Commit: selection.Commit,
		WouldFetch: selection.FetchedUpstream, WouldFastForward: selection.FastForwarded,
		CopyFiles: copyFiles, CreateDirs: append([]string{}, settings.CreateDirs...),
		HandoffSeeded: handoffSeeded,
		Session:       tmuxx.NormalizeSessionName(settings.SessionPrefix + repoName + "-" + opts.Title), Windows: windows,
	}, nil
}
