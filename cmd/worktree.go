package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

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
		Use:   "worktree (--new <title> [--tmux] | --list) [--json]",
		Short: "Prepare or list git worktrees for a task branch",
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
			"--list prints the grove-managed worktrees (those under .worktrees/) for\n" +
			"the current repo instead of creating one; it is mutually exclusive with\n" +
			"--new.\n\n" +
			"--json switches stdout to a single JSON object (with --new) or a JSON\n" +
			"array (with --list) instead of plain text. Human-readable logging always\n" +
			"stays on stderr.",
		Args: cobra.NoArgs,
		RunE: runWorktree,
	}
	c.Flags().String("new", "", "title (slug) for the new worktree and branch")
	c.Flags().Bool("tmux", false, "prepare a detached tmux session for the worktree")
	c.Flags().Bool("list", false, "list grove-managed worktrees for the current repo")
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout instead of plain text")
	return c
}

func runWorktree(cmd *cobra.Command, _ []string) error {
	title, _ := cmd.Flags().GetString("new")
	useTmux, _ := cmd.Flags().GetBool("tmux")
	list, _ := cmd.Flags().GetBool("list")
	useJSON, _ := cmd.Flags().GetBool("json")
	newGiven := cmd.Flags().Changed("new")

	switch {
	case newGiven && list:
		return errors.New("--new and --list are mutually exclusive")
	case list && useTmux:
		return errors.New("--tmux applies only to --new, not --list")
	case !newGiven && !list:
		return errors.New("either --new <title> or --list is required")
	case list:
		return runWorktreeList(useJSON)
	default:
		return runWorktreeNew(title, useTmux, useJSON)
	}
}

// worktreeNewResult is the --new --json payload. session is nil whenever no
// tmux session applies (either --tmux was not passed, or tmux was absent and
// the session step was skipped).
type worktreeNewResult struct {
	Path           string  `json:"path"`
	Branch         string  `json:"branch"`
	Created        bool    `json:"created"`
	Session        *string `json:"session"`
	SessionCreated bool    `json:"session_created"`
}

func runWorktreeNew(title string, useTmux, useJSON bool) error {
	if err := gitx.ValidateSlug(title); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// Placement, naming, the local exclude file, and the registered-worktree
	// checks all key off the MAIN repository root, so `worktree --new` behaves
	// identically from the main checkout, any subdirectory, or inside a linked
	// worktree. (RepoRoot/--show-toplevel would return the linked worktree's
	// own toplevel there, nesting a second .worktrees/ and mis-naming the
	// session after the worktree dir instead of the repo.)
	root, err := gitx.MainRepoRoot()
	if err != nil {
		return err
	}
	// The copy SOURCE, by contrast, stays the CURRENT worktree's toplevel: when
	// handing off from an active worktree the freshest local files (.env, etc.)
	// live there, and `git worktree add` (run from here) branches off the
	// current HEAD anyway -- so seeding from the current tree is consistent.
	copySrc, err := gitx.RepoRoot()
	if err != nil {
		return err
	}
	repoName := filepath.Base(root)
	worktreeDir := filepath.Join(root, ".worktrees", repoName+"-"+title)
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
	created := !registered
	if registered {
		fmt.Fprintf(os.Stderr, "worktree already exists at %s (reusing)\n", worktreeDir)
	} else {
		exists, err := gitx.BranchExists(root, branch)
		if err != nil {
			return err
		}
		// Run the add from the current worktree (copySrc) so a freshly created
		// branch is based on the current HEAD, not the main checkout's.
		if err := gitx.AddWorktree(copySrc, worktreeDir, branch, !exists); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "created worktree at %s on branch %s\n", worktreeDir, branch)
	}

	// Copy from the current worktree (copySrc), skipping .git and .worktrees as
	// today. When copySrc is a linked worktree its .git is a *file*, not a dir;
	// the recursive scan handles that fine (it only matches copy_patterns by
	// name, and .git never matches), so it never trips on the gitdir pointer.
	skipDirs := append([]string{".git", "node_modules", ".worktrees"}, cfg.CreateDirs...)
	copied, err := fsx.CopyMatching(copySrc, worktreeDir, cfg.CopyPatterns, skipDirs)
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

	var session *string
	sessionCreated := false
	if useTmux {
		s, sc, err := setupTmux(cfg, repoName, title, worktreeDir)
		if err != nil {
			return err
		}
		if s != "" {
			session = &s
			sessionCreated = sc
		}
	}

	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&worktreeNewResult{
			Path:           worktreeDir,
			Branch:         branch,
			Created:        created,
			Session:        session,
			SessionCreated: sessionCreated,
		})
	}

	fmt.Fprintln(os.Stdout, worktreeDir)
	return nil
}

// worktreeListEntry is one element of the --list --json array.
type worktreeListEntry struct {
	Title  string `json:"title"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
}

func runWorktreeList(useJSON bool) error {
	// Enumerate the MAIN root's .worktrees/, so --list returns the same set
	// from the main checkout, any subdirectory, and inside any linked worktree
	// (RepoRoot would return a linked worktree's own toplevel, whose
	// .worktrees/ is empty -- the bug this fixes).
	root, err := gitx.MainRepoRoot()
	if err != nil {
		return err
	}
	items, err := gitx.ListManagedWorktrees(root)
	if err != nil {
		return err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Title < items[j].Title })

	if useJSON {
		entries := make([]worktreeListEntry, len(items))
		for i, it := range items {
			entries[i] = worktreeListEntry{Title: it.Title, Branch: it.Branch, Path: it.Path}
		}
		return json.NewEncoder(os.Stdout).Encode(entries)
	}

	if len(items) == 0 {
		fmt.Fprintln(os.Stderr, "no worktrees")
		return nil
	}
	for _, it := range items {
		fmt.Fprintf(os.Stdout, "%s\t%s\t%s\n", it.Title, it.Branch, it.Path)
	}
	return nil
}

// setupTmux prepares (but never attaches to) a detached tmux session for the
// worktree. If tmux is not on PATH, it skips the session step entirely with
// a stderr notice rather than failing the command. It returns the session
// name (empty if skipped) and whether the session was newly created (as
// opposed to reused).
func setupTmux(cfg config.Config, repoName, title, worktreeDir string) (session string, created bool, err error) {
	if !tmuxx.Available() {
		fmt.Fprintln(os.Stderr, "tmux not found; skipping session setup")
		return "", false, nil
	}
	session = cfg.SessionPrefix + repoName + "-" + title

	if tmuxx.SessionExists(session) {
		fmt.Fprintf(os.Stderr, "tmux session %s already exists\n", session)
	} else {
		if err := tmuxx.CreateSession(session, worktreeDir, cfg.TmuxWindows); err != nil {
			return "", false, err
		}
		fmt.Fprintf(os.Stderr, "created tmux session %s\n", session)
		created = true
	}

	fmt.Fprintf(os.Stderr, "tmux session ready: %s (tmux attach -t %s)\n", session, session)
	return session, created, nil
}
