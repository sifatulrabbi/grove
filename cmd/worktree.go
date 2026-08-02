package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/internal/workflow"
	"github.com/spf13/cobra"
)

// newWorktreeCmd is the compatibility interface for the original flag-based
// worktree command. The domain behavior lives in internal/workflow so newer
// intent-oriented commands can share the same safety invariants.
func newWorktreeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "worktree (--new <title> [--tmux] [--open-claude] [--goal <text>] | --list | --rm <title> [--force]) [--json]",
		Short: "Prepare, list, or remove git worktrees for a task branch",
		Long: "Create (or reuse) a git worktree at <repo-root>/.worktrees/<repo>-<title>\n" +
			"on branch <branch_prefix><title>, seed it with local files matching\n" +
			"copy_patterns, and create the create_dirs scaffold. Idempotent.\n\n" +
			"The .worktrees/ directory lives inside the repo, so grove ensures it is\n" +
			"ignored via .git/info/exclude (never the tracked .gitignore).\n\n" +
			"With --tmux, prepare a detached tmux session with the configured windows\n" +
			"(idempotent; an existing session is reused). grove never attaches or\n" +
			"switches you into it -- it prints how to attach yourself and exits. If\n" +
			"tmux is not on PATH, the session step is skipped with a notice and the\n" +
			"command still succeeds.\n\n" +
			"With --open-claude (which implies --tmux), grove launches the configured\n" +
			"Claude CLI in the session's claude window and submits a kickoff message.\n" +
			"It only launches when that pane is sitting at a shell prompt, so re-runs\n" +
			"never start a second Claude over a running one.\n\n" +
			"With --goal <text>, grove seeds <worktree>/.planning/HANDOFF.md from a\n" +
			"template with that goal (never overwriting an existing note).\n\n" +
			"--list prints the grove-managed worktrees (those under .worktrees/) for\n" +
			"the current repo, including each one's tmux session and claude status.\n\n" +
			"--rm <title> removes a grove-managed worktree: it removes the worktree,\n" +
			"kills its tmux session (if any), and deletes its branch (merged-only\n" +
			"unless --force). --force also allows removing a dirty worktree.\n\n" +
			"--new, --list, and --rm are mutually exclusive.\n\n" +
			"--json switches stdout to a single JSON object (with --new or --rm) or a\n" +
			"JSON array (with --list) instead of plain text. Human-readable logging\n" +
			"always stays on stderr.",
		Args: cobra.NoArgs,
		RunE: runWorktree,
	}
	c.Flags().String("new", "", "title (slug) for the new worktree and branch")
	c.Flags().Bool("tmux", false, "prepare a detached tmux session for the worktree")
	c.Flags().Bool("open-claude", false, "launch the configured Claude CLI in the session's claude window (implies --tmux)")
	c.Flags().String("goal", "", "seed .planning/HANDOFF.md with this goal (only with --new)")
	c.Flags().Bool("list", false, "list grove-managed worktrees for the current repo")
	c.Flags().String("rm", "", "remove the worktree, tmux session, and branch for the given title")
	c.Flags().Bool("force", false, "with --rm, remove a dirty worktree and delete an unmerged branch")
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout instead of plain text")
	return c
}

func runWorktree(cmd *cobra.Command, _ []string) error {
	title, _ := cmd.Flags().GetString("new")
	useTmux, _ := cmd.Flags().GetBool("tmux")
	openClaude, _ := cmd.Flags().GetBool("open-claude")
	goal, _ := cmd.Flags().GetString("goal")
	goalGiven := cmd.Flags().Changed("goal")
	list, _ := cmd.Flags().GetBool("list")
	rmTitle, _ := cmd.Flags().GetString("rm")
	rmGiven := cmd.Flags().Changed("rm")
	force, _ := cmd.Flags().GetBool("force")
	useJSON, _ := cmd.Flags().GetBool("json")
	newGiven := cmd.Flags().Changed("new")

	if openClaude {
		useTmux = true
	}

	switch {
	case newGiven && list:
		return errors.New("--new and --list are mutually exclusive")
	case rmGiven && newGiven:
		return errors.New("--rm and --new are mutually exclusive")
	case rmGiven && list:
		return errors.New("--rm and --list are mutually exclusive")
	case rmGiven && (useTmux || goalGiven):
		return errors.New("--tmux, --open-claude, and --goal do not apply to --rm")
	case list && openClaude:
		return errors.New("--open-claude applies only to --new, not --list")
	case list && goalGiven:
		return errors.New("--goal applies only to --new, not --list")
	case list && useTmux:
		return errors.New("--tmux applies only to --new, not --list")
	case goalGiven && !newGiven:
		return errors.New("--goal requires --new")
	case openClaude && !newGiven:
		return errors.New("--open-claude requires --new")
	case force && !rmGiven:
		return errors.New("--force applies only to --rm")
	case !newGiven && !list && !rmGiven:
		return errors.New("one of --new <title>, --list, or --rm <title> is required")
	case rmGiven:
		return runWorktreeRemove(rmTitle, force, useJSON)
	case list:
		return runWorktreeList(useJSON)
	default:
		return runWorktreeNew(title, useTmux, openClaude, goalGiven, goal, useJSON)
	}
}

// These remain package variables so existing command tests can shorten the
// best-effort legacy trust watcher without sleeping for production timeouts.
var (
	trustPollInterval        = 400 * time.Millisecond
	trustPollTimeoutOverride time.Duration
)

func legacyWorkflowEngine() *workflow.Engine {
	e := workflow.NewEngine(os.Stderr)
	e.Tmux = tmuxx.DefaultClient()
	e.TrustPollInterval = trustPollInterval
	e.TrustPollTimeoutOverride = trustPollTimeoutOverride
	return e
}

func legacyWorktreeSettings(cfg config.Config) workflow.WorktreeSettings {
	return workflow.WorktreeSettings{
		BranchPrefix: cfg.BranchPrefix, CopyPatterns: cfg.CopyPatterns,
		CreateDirs: cfg.CreateDirs, SessionPrefix: cfg.SessionPrefix,
		TmuxWindows: cfg.TmuxWindows,
	}
}

// worktreeNewResult freezes the old --new --json schema at the compatibility
// boundary. The shared workflow result remains agent-neutral.
type worktreeNewResult struct {
	Path                string  `json:"path"`
	Branch              string  `json:"branch"`
	Created             bool    `json:"created"`
	Session             *string `json:"session"`
	SessionCreated      bool    `json:"session_created"`
	HandoffSeeded       bool    `json:"handoff_seeded"`
	ClaudeLaunched      bool    `json:"claude_launched"`
	TrustPromptAccepted bool    `json:"trust_prompt_accepted"`
}

func runWorktreeNew(title string, useTmux, openClaude, goalGiven bool, goal string, useJSON bool) error {
	// Preserve legacy error ordering: an invalid slug is rejected before Grove
	// attempts to read configuration.
	if err := gitx.ValidateSlug(title); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	engine := legacyWorkflowEngine()
	prepared, err := engine.CreateWorktree(legacyWorktreeSettings(cfg), workflow.CreateWorktreeOptions{
		Title: title, UseTmux: useTmux, GoalGiven: goalGiven, Goal: goal,
	})
	if err != nil {
		return err
	}
	claudeLaunched := false
	trustAccepted := false
	if openClaude && prepared.Session != nil {
		launched, trusted, err := engine.LaunchLegacyClaude(cfg, *prepared.Session, title, prepared.Branch, prepared.Path)
		if err != nil {
			return err
		}
		claudeLaunched, trustAccepted = launched, trusted
	}
	result := worktreeNewResult{
		Path: prepared.Path, Branch: prepared.Branch, Created: prepared.Created,
		Session: prepared.Session, SessionCreated: prepared.SessionCreated,
		HandoffSeeded: prepared.HandoffSeeded, ClaudeLaunched: claudeLaunched,
		TrustPromptAccepted: trustAccepted,
	}
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintln(os.Stdout, prepared.Path)
	return nil
}

// worktreeListEntry freezes the old --list --json schema. Generic workflow
// window status becomes ClaudeRunning only here, for compatibility.
type worktreeListEntry struct {
	Title         string  `json:"title"`
	Branch        string  `json:"branch"`
	Path          string  `json:"path"`
	Session       *string `json:"session"`
	SessionActive bool    `json:"session_active"`
	ClaudeRunning bool    `json:"claude_running"`
	SessionColumn string  `json:"-"`
	ClaudeColumn  string  `json:"-"`
}

func runWorktreeList(useJSON bool) error {
	// Preserve the old contract that "not inside a git repository" wins over a
	// configuration parse error when listing.
	if _, err := gitx.MainRepoRoot(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	managed, err := legacyWorkflowEngine().ListWorktrees(workflow.ListWorktreesOptions{
		SessionPrefix: cfg.SessionPrefix,
		StatusWindow:  cfg.ClaudeWindow,
	})
	if err != nil {
		return err
	}
	entries := make([]worktreeListEntry, len(managed))
	for i, item := range managed {
		entries[i] = worktreeListEntry{
			Title: item.Title, Branch: item.Branch, Path: item.Path,
			Session: item.Session, SessionActive: item.SessionActive,
			ClaudeRunning: item.WindowBusy, SessionColumn: item.SessionColumn,
			ClaudeColumn: item.WindowColumn,
		}
	}
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(entries)
	}
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, "no worktrees")
		return nil
	}
	for _, entry := range entries {
		fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%s\t%s\n", entry.Title, entry.Branch, entry.Path, entry.SessionColumn, entry.ClaudeColumn)
	}
	return nil
}

func runWorktreeRemove(title string, force, useJSON bool) error {
	if err := gitx.ValidateSlug(title); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	result, err := legacyWorkflowEngine().RemoveWorktree(legacyWorktreeSettings(cfg), workflow.RemoveWorktreeOptions{Title: title, Force: force})
	if err != nil {
		return err
	}
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintln(os.Stdout, result.Path)
	return nil
}
