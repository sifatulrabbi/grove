package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/fsx"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/spf13/cobra"
)

// newWorktreeCmd builds a fresh "worktree" subcommand. See newRootCmd for why
// this is a constructor rather than a package-level *cobra.Command.
func newWorktreeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "worktree --new <title> [--tmux]",
		Short: "Prepare a git worktree for a new task branch",
		Long: "Create (or reuse) a git worktree at <repo-root>/.worktrees/<title>\n" +
			"on branch <branch_prefix><title>, seed it with local files matching\n" +
			"copy_patterns, and create the create_dirs scaffold. Idempotent.\n\n" +
			"The .worktrees/ directory lives inside the repo, so grove ensures it is\n" +
			"ignored via .git/info/exclude (never the tracked .gitignore).\n\n" +
			"With --tmux, prepare a detached tmux session with the configured windows\n" +
			"(idempotent; an existing session is reused). grove never attaches or\n" +
			"switches you into it -- it prints how to attach yourself and exits. If\n" +
			"tmux is not on PATH, the session step is skipped with a notice and the\n" +
			"command still succeeds.",
		Args: cobra.NoArgs,
		RunE: runWorktree,
	}
	c.Flags().String("new", "", "title (slug) for the new worktree and branch")
	c.Flags().Bool("tmux", false, "prepare a detached tmux session for the worktree")
	_ = c.MarkFlagRequired("new")
	return c
}

func runWorktree(cmd *cobra.Command, _ []string) error {
	title, _ := cmd.Flags().GetString("new")
	useTmux, _ := cmd.Flags().GetBool("tmux")

	if err := gitx.ValidateSlug(title); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	root, err := gitx.RepoRoot()
	if err != nil {
		return err
	}
	repoName := filepath.Base(root)
	worktreeDir := filepath.Join(root, ".worktrees", title)
	branch := cfg.BranchPrefix + title

	// .worktrees/ now lives inside the repo, so git would otherwise report it
	// as untracked; ignore it locally (never touching the tracked .gitignore).
	if err := gitx.EnsureExcluded(root, ".worktrees/"); err != nil {
		return err
	}

	registered, err := gitx.IsRegisteredWorktree(root, worktreeDir)
	if err != nil {
		return err
	}
	if registered {
		fmt.Fprintf(os.Stderr, "worktree already exists at %s (reusing)\n", worktreeDir)
	} else {
		exists, err := gitx.BranchExists(root, branch)
		if err != nil {
			return err
		}
		if err := gitx.AddWorktree(root, worktreeDir, branch, !exists); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "created worktree at %s on branch %s\n", worktreeDir, branch)
	}

	skipDirs := append([]string{".git", "node_modules", ".worktrees"}, cfg.CreateDirs...)
	copied, err := fsx.CopyMatching(root, worktreeDir, cfg.CopyPatterns, skipDirs)
	if err != nil {
		return err
	}
	for _, rel := range copied {
		fmt.Fprintf(os.Stderr, "copied %s\n", rel)
	}

	for _, d := range cfg.CreateDirs {
		if err := os.MkdirAll(filepath.Join(worktreeDir, d), 0o755); err != nil {
			return fmt.Errorf("cannot create %s: %v", d, err)
		}
	}

	if useTmux {
		if err := setupTmux(cfg, repoName, title, worktreeDir); err != nil {
			return err
		}
	}

	fmt.Fprintln(os.Stdout, worktreeDir)
	return nil
}

// setupTmux prepares (but never attaches to) a detached tmux session for the
// worktree. If tmux is not on PATH, it skips the session step entirely with
// a stderr notice rather than failing the command.
func setupTmux(cfg config.Config, repoName, title, worktreeDir string) error {
	if !tmuxx.Available() {
		fmt.Fprintln(os.Stderr, "tmux not found; skipping session setup")
		return nil
	}
	session := cfg.SessionPrefix + repoName + "-" + title

	if tmuxx.SessionExists(session) {
		fmt.Fprintf(os.Stderr, "tmux session %s already exists\n", session)
	} else {
		if err := tmuxx.CreateSession(session, worktreeDir, cfg.TmuxWindows); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "created tmux session %s\n", session)
	}

	fmt.Fprintf(os.Stderr, "tmux session ready: %s (tmux attach -t %s)\n", session, session)
	return nil
}
