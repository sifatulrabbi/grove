// Package workflow coordinates Grove's repository, worktree, and tmux
// primitives. It contains no Cobra or stdout rendering so both the legacy CLI
// and the intent-oriented commands can reuse the same safety invariants.
package workflow

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/sifatulrabbi/grove/internal/fsx"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/templates"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

// Engine coordinates workflows and writes human-readable progress to Err.
// Results are returned as values so callers can choose their own output format.
type Engine struct {
	Err io.Writer

	// TrustPollInterval and TrustPollTimeoutOverride are hooks for keeping the
	// legacy Claude watcher deterministic in tests. Zero selects production
	// defaults.
	TrustPollInterval        time.Duration
	TrustPollTimeoutOverride time.Duration
}

// NewEngine returns a workflow engine that reports progress to errOut.
func NewEngine(errOut io.Writer) *Engine {
	if errOut == nil {
		errOut = io.Discard
	}
	return &Engine{Err: errOut}
}

// CreateWorktreeOptions describes agent-neutral worktree preparation.
type CreateWorktreeOptions struct {
	Title     string
	UseTmux   bool
	GoalGiven bool
	Goal      string
}

// WorktreeSettings are the profile-resolved settings needed by the worktree
// workflow. The engine intentionally does not depend on agent configuration.
type WorktreeSettings struct {
	BranchPrefix  string
	CopyPatterns  []string
	CreateDirs    []string
	SessionPrefix string
	TmuxWindows   []string
}

// WorktreeResult is the agent-neutral result of creating or reusing a
// worktree. Command layers define their own versioned JSON representations.
type WorktreeResult struct {
	Path           string
	Branch         string
	Disposition    BranchDisposition
	Created        bool
	Session        *string
	SessionCreated bool
	HandoffSeeded  bool
}

// CreateWorktree creates or reuses a Grove-managed worktree. It deliberately
// resolves the main repository for placement but the current worktree for
// copy sources, preserving handoffs made from linked worktrees.
func (e *Engine) CreateWorktree(settings WorktreeSettings, opts CreateWorktreeOptions) (WorktreeResult, error) {
	if err := gitx.ValidateSlug(opts.Title); err != nil {
		return WorktreeResult{}, err
	}

	root, err := gitx.MainRepoRoot()
	if err != nil {
		return WorktreeResult{}, err
	}
	copySrc, err := gitx.RepoRoot()
	if err != nil {
		return WorktreeResult{}, err
	}
	repoName := filepath.Base(root)
	worktreeDir := filepath.Join(root, ".worktrees", repoName+"-"+opts.Title)
	branch := settings.BranchPrefix + opts.Title

	if err := gitx.EnsureExcluded(root, ".worktrees/"); err != nil {
		return WorktreeResult{}, err
	}

	registered, err := gitx.IsRegisteredWorktree(root, worktreeDir)
	if err != nil {
		return WorktreeResult{}, err
	}
	created := !registered
	disposition := BranchUnknown
	if registered {
		fmt.Fprintf(e.Err, "worktree already exists at %s (reusing)\n", worktreeDir)
		if p, ok, err := readWorktreeProvenance(root, worktreeDir); err == nil && ok {
			disposition = p.Disposition
		} else if err != nil {
			fmt.Fprintf(e.Err, "warning: %v; treating branch ownership as unknown\n", err)
		}
	} else {
		exists, err := gitx.BranchExists(root, branch)
		if err != nil {
			return WorktreeResult{}, err
		}
		if err := gitx.AddWorktree(copySrc, worktreeDir, branch, !exists); err != nil {
			return WorktreeResult{}, err
		}
		if exists {
			disposition = BranchAdopted
		} else {
			disposition = BranchCreated
		}
		if err := writeWorktreeProvenance(root, worktreeDir, worktreeProvenance{
			Title: opts.Title, Branch: branch, Disposition: disposition,
		}); err != nil {
			return WorktreeResult{}, fmt.Errorf("recording Grove worktree provenance: %v", err)
		}
		fmt.Fprintf(e.Err, "created worktree at %s on branch %s\n", worktreeDir, branch)
	}

	skipDirs := append([]string{".git", "node_modules", ".worktrees"}, settings.CreateDirs...)
	copied, err := fsx.CopyMatching(copySrc, worktreeDir, settings.CopyPatterns, skipDirs)
	if err != nil {
		return WorktreeResult{}, err
	}
	for _, rel := range copied {
		fmt.Fprintf(e.Err, "copied %s\n", rel)
	}
	for _, d := range settings.CreateDirs {
		if err := os.MkdirAll(filepath.Join(worktreeDir, d), 0o755); err != nil {
			return WorktreeResult{}, fmt.Errorf("cannot create %s: %v", d, err)
		}
	}

	handoffSeeded := false
	if opts.GoalGiven {
		seeded, err := e.SeedHandoff(worktreeDir, opts.Goal)
		if err != nil {
			return WorktreeResult{}, err
		}
		handoffSeeded = seeded
	}

	var session *string
	sessionCreated := false
	if opts.UseTmux {
		sr, err := PrepareSession(SessionOptions{
			Prefix:     settings.SessionPrefix,
			RepoName:   repoName,
			Title:      opts.Title,
			WorkingDir: worktreeDir,
			Windows:    settings.TmuxWindows,
			Err:        e.Err,
		})
		if err != nil {
			return WorktreeResult{}, err
		}
		if sr.Name != "" {
			s := sr.Name
			session = &s
			sessionCreated = sr.Created
		}
	}

	return WorktreeResult{
		Path:           worktreeDir,
		Branch:         branch,
		Disposition:    disposition,
		Created:        created,
		Session:        session,
		SessionCreated: sessionCreated,
		HandoffSeeded:  handoffSeeded,
	}, nil
}

// SeedHandoff creates a handoff note without ever overwriting an existing one.
func (e *Engine) SeedHandoff(worktreeDir, goal string) (bool, error) {
	planningDir := filepath.Join(worktreeDir, ".planning")
	handoffPath := filepath.Join(planningDir, "HANDOFF.md")
	if _, err := os.Stat(handoffPath); err == nil {
		fmt.Fprintf(e.Err, "handoff note already exists at %s (leaving it untouched)\n", handoffPath)
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(planningDir, 0o755); err != nil {
		return false, fmt.Errorf("cannot create %s: %v", planningDir, err)
	}
	content, err := templates.RenderHandoff(goal)
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(handoffPath, []byte(content), 0o644); err != nil {
		return false, err
	}
	fmt.Fprintf(e.Err, "seeded handoff note at %s\n", handoffPath)
	return true, nil
}

// ListWorktreesOptions controls session probing for managed worktrees.
// StatusWindow may select any window; the workflow does not assign semantics
// to its name.
type ListWorktreesOptions struct {
	SessionPrefix string
	StatusWindow  string
}

// ManagedWorktree is one Grove-managed worktree and generic selected-window
// status. Command layers may map WindowBusy to a compatibility-specific name.
type ManagedWorktree struct {
	Title         string
	Branch        string
	Path          string
	Session       *string
	SessionActive bool
	WindowBusy    bool
	SessionColumn string
	WindowColumn  string
}

// ListWorktrees lists all Grove-managed worktrees for the main repository.
func (e *Engine) ListWorktrees(opts ListWorktreesOptions) ([]ManagedWorktree, error) {
	root, err := gitx.MainRepoRoot()
	if err != nil {
		return nil, err
	}
	items, err := gitx.ListManagedWorktrees(root)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Title < items[j].Title })

	repoName := filepath.Base(root)
	tmuxAvail := tmuxx.Available()
	entries := make([]ManagedWorktree, len(items))
	for i, it := range items {
		st := SessionStatusFor(opts.SessionPrefix, repoName, it.Title, opts.StatusWindow, tmuxAvail)
		entries[i] = ManagedWorktree{
			Title:         it.Title,
			Branch:        it.Branch,
			Path:          it.Path,
			Session:       st.Session,
			SessionActive: st.Active,
			WindowBusy:    st.WindowBusy,
			SessionColumn: st.SessionColumn,
			WindowColumn:  st.WindowColumn,
		}
	}
	return entries, nil
}

// RemoveWorktreeOptions controls safe removal of one managed worktree.
type RemoveWorktreeOptions struct {
	Title string
	Force bool
}

// WorktreeRemoveResult reports the outcome of worktree removal and its
// best-effort session and branch cleanup.
type WorktreeRemoveResult struct {
	Path              string            `json:"path"`
	Removed           bool              `json:"removed"`
	SessionKilled     bool              `json:"session_killed"`
	Branch            string            `json:"branch,omitempty"`
	BranchDisposition BranchDisposition `json:"branch_disposition"`
	BranchDeleted     bool              `json:"branch_deleted"`
}

// RemoveWorktree removes only a git-registered Grove worktree, then attempts
// to clean up its exact tmux session and actual checked-out branch.
func (e *Engine) RemoveWorktree(settings WorktreeSettings, opts RemoveWorktreeOptions) (WorktreeRemoveResult, error) {
	if err := gitx.ValidateSlug(opts.Title); err != nil {
		return WorktreeRemoveResult{}, err
	}
	root, err := gitx.MainRepoRoot()
	if err != nil {
		return WorktreeRemoveResult{}, err
	}
	repoName := filepath.Base(root)
	worktreeDir := filepath.Join(root, ".worktrees", repoName+"-"+opts.Title)
	session := tmuxx.NormalizeSessionName(settings.SessionPrefix + repoName + "-" + opts.Title)

	registered, err := gitx.IsRegisteredWorktree(root, worktreeDir)
	if err != nil {
		return WorktreeRemoveResult{}, err
	}
	if !registered {
		return WorktreeRemoveResult{}, fmt.Errorf("no grove-managed worktree registered at %s", worktreeDir)
	}

	actualBranch, err := gitx.WorktreeBranch(root, worktreeDir)
	if err != nil {
		return WorktreeRemoveResult{}, err
	}
	provenance, provenanceOK, provenanceErr := readWorktreeProvenance(root, worktreeDir)
	disposition := BranchUnknown
	if provenanceOK && provenanceErr == nil {
		disposition = provenance.Disposition
	} else if provenanceErr != nil {
		fmt.Fprintf(e.Err, "warning: %v; treating branch ownership as unknown\n", provenanceErr)
	}
	if err := gitx.RemoveWorktree(root, worktreeDir, opts.Force); err != nil {
		return WorktreeRemoveResult{}, fmt.Errorf("removing worktree %s: %v", worktreeDir, err)
	}
	fmt.Fprintf(e.Err, "removed worktree at %s\n", worktreeDir)
	if err := removeWorktreeProvenance(root, worktreeDir); err != nil {
		fmt.Fprintf(e.Err, "worktree removed, but Grove provenance could not be removed: %v\n", err)
	}

	sessionKilled := false
	switch {
	case !tmuxx.Available():
		fmt.Fprintf(e.Err, "tmux not found; leaving any session %s in place\n", session)
	case !tmuxx.SessionExists(session):
		fmt.Fprintf(e.Err, "no tmux session %s to kill\n", session)
	default:
		if err := tmuxx.KillSession(session); err != nil {
			fmt.Fprintf(e.Err, "worktree removed, but tmux session %s could not be killed: %v\n", session, err)
		} else {
			sessionKilled = true
			fmt.Fprintf(e.Err, "killed tmux session %s\n", session)
		}
	}

	branchDeleted := false
	branchOwned := provenanceOK && provenanceErr == nil && provenance.Disposition == BranchCreated && actualBranch != "" && provenance.Branch == actualBranch
	if !branchOwned {
		reason := "Grove cannot prove it created this branch"
		switch {
		case actualBranch == "":
			reason = "worktree was detached"
		case provenanceOK && provenanceErr == nil && provenance.Branch != actualBranch:
			reason = fmt.Sprintf("worktree moved from recorded branch %s", provenance.Branch)
		case provenanceOK && provenance.Disposition == BranchAdopted:
			reason = "branch was adopted"
		}
		if actualBranch == "" {
			fmt.Fprintf(e.Err, "no branch deleted: %s\n", reason)
		} else {
			fmt.Fprintf(e.Err, "branch %s kept: %s\n", actualBranch, reason)
		}
	} else if err := gitx.DeleteBranch(root, actualBranch, opts.Force); err != nil {
		fmt.Fprintf(e.Err, "worktree removed, but branch %s kept: %v\n", actualBranch, err)
	} else {
		branchDeleted = true
		fmt.Fprintf(e.Err, "deleted branch %s\n", actualBranch)
	}

	return WorktreeRemoveResult{
		Path:              worktreeDir,
		Removed:           true,
		SessionKilled:     sessionKilled,
		Branch:            actualBranch,
		BranchDisposition: disposition,
		BranchDeleted:     branchDeleted,
	}, nil
}
