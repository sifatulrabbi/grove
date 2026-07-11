package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/fsx"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/templates"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/spf13/cobra"
)

// newWorktreeCmd builds a fresh "worktree" subcommand. See newRootCmd for why
// this is a constructor rather than a package-level *cobra.Command.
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

	// --open-claude implies --tmux: the CLI is launched inside the session.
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

// worktreeNewResult is the --new --json payload. session is nil whenever no
// tmux session applies (either --tmux was not passed, or tmux was absent and
// the session step was skipped).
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

	// Seed the handoff note before touching tmux: even if launching Claude
	// later fails, the note is written and idempotent re-runs never clobber it.
	handoffSeeded := false
	if goalGiven {
		seeded, err := seedHandoff(worktreeDir, goal)
		if err != nil {
			return err
		}
		handoffSeeded = seeded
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

	// Launch Claude only when a real session exists. When tmux was absent,
	// setupTmux already printed the skip notice and session is nil, so we
	// simply do not launch (claude_launched stays false).
	claudeLaunched := false
	trustAccepted := false
	if openClaude && session != nil {
		launched, trusted, err := launchClaude(cfg, *session, title, branch, worktreeDir)
		if err != nil {
			return err
		}
		claudeLaunched = launched
		trustAccepted = trusted
	}

	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&worktreeNewResult{
			Path:                worktreeDir,
			Branch:              branch,
			Created:             created,
			Session:             session,
			SessionCreated:      sessionCreated,
			HandoffSeeded:       handoffSeeded,
			ClaudeLaunched:      claudeLaunched,
			TrustPromptAccepted: trustAccepted,
		})
	}

	fmt.Fprintln(os.Stdout, worktreeDir)
	return nil
}

// seedHandoff writes <worktreeDir>/.planning/HANDOFF.md from the embedded
// template with goal filling the Goal section, unless a note already exists
// there (in which case it is left untouched). It returns whether a note was
// written. The .planning directory is created if absent, so --goal works even
// when create_dirs is overridden without it.
func seedHandoff(worktreeDir, goal string) (bool, error) {
	planningDir := filepath.Join(worktreeDir, ".planning")
	handoffPath := filepath.Join(planningDir, "HANDOFF.md")

	if _, err := os.Stat(handoffPath); err == nil {
		fmt.Fprintf(os.Stderr, "handoff note already exists at %s (leaving it untouched)\n", handoffPath)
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
	fmt.Fprintf(os.Stderr, "seeded handoff note at %s\n", handoffPath)
	return true, nil
}

// substituteKickoff replaces the {title}, {branch}, and {path} placeholders in
// the kickoff message with the worktree's actual values.
func substituteKickoff(msg, title, branch, path string) string {
	return strings.NewReplacer(
		"{title}", title,
		"{branch}", branch,
		"{path}", path,
	).Replace(msg)
}

// buildClaudeLaunchLine builds the single shell line grove types into the
// claude window. Because claude_command may be a shell alias (invisible to
// exec.LookPath), the availability check and invocation both run inside the
// window's interactive shell: it prefers command, falling back to fallback.
// The kickoff message is passed as one fully single-quoted argument so its
// spaces, quotes, and shell metacharacters are inert.
func buildClaudeLaunchLine(command, fallback, msg string) string {
	q := tmuxx.ShellSingleQuote(msg)
	return fmt.Sprintf("if command -v %s >/dev/null 2>&1; then %s %s; else %s %s; fi",
		command, command, q, fallback, q)
}

// trustPromptMarker is the verbatim option text Claude Code shows on its
// folder-trust screen. grove requires this exact string before ever sending a
// keystroke, so it can never act on a lookalike.
const trustPromptMarker = "Yes, I trust this folder"

// claudeInputMarker prefixes a message Claude Code has taken into its input /
// conversation view. It is the discriminator that makes ready-detection immune
// to the shell echo of the launch line: the instant grove types that line, the
// pane echoes `<prompt> if command -v ...; then claude-fable '<kickoff>'; ...`,
// which contains the full kickoff text but is NOT prefixed by this marker (it
// starts with the shell prompt and "if command -v"). Matching the kickoff only
// when it follows this marker means grove never mistakes its own echoed launch
// line for a running Claude and bails before the trust prompt even appears.
const claudeInputMarker = "❯ "

// claudeReadyMarkers are bits of Claude Code's running-UI chrome that the shell
// never prints, so seeing any of them means Claude is already past trust and the
// watcher can exit immediately instead of waiting out the timeout. These track
// Claude Code's current UI text and may need updating if that text changes (the
// watcher is best-effort and can be disabled with trust_prompt_wait = 0).
var claudeReadyMarkers = []string{
	"esc to interrupt", // shown while a turn is running
	"? for shortcuts",  // input-box footer once the prompt is live
}

// trustPollInterval and trustPollTimeoutOverride tune the folder-trust
// watcher's cadence. They are package vars (not constants) solely so the
// in-package tests can shrink them and avoid real multi-second waits;
// production uses trustPollInterval below and a timeout derived from
// trust_prompt_wait (override left zero).
var (
	trustPollInterval        = 400 * time.Millisecond
	trustPollTimeoutOverride time.Duration
)

// launchClaude sends the kickoff line into the session's claude window. It
// resolves the configured window (falling back to the session's last window
// with a notice when it is absent), then guards against a double launch: it
// only sends when the pane is sitting at a shell prompt. After launching it
// runs the folder-trust watcher. It returns whether it launched and whether it
// auto-accepted the folder-trust prompt.
func launchClaude(cfg config.Config, session, title, branch, path string) (launched, trustAccepted bool, err error) {
	windows, err := tmuxx.ListWindows(session)
	if err != nil {
		return false, false, err
	}

	windowName := cfg.ClaudeWindow
	found := false
	for _, w := range windows {
		if w == windowName {
			found = true
			break
		}
	}
	if !found {
		if len(windows) == 0 {
			fmt.Fprintf(os.Stderr, "no windows in session %s; skipping claude launch\n", session)
			return false, false, nil
		}
		last := windows[len(windows)-1]
		fmt.Fprintf(os.Stderr, "claude window %q not found in %s; using last window %q\n", windowName, session, last)
		windowName = last
	}
	target := session + ":" + windowName

	// Double-launch guard: a shell means the pane is idle and ready; anything
	// else means a program (likely Claude) is already running there.
	paneCmd, err := tmuxx.PaneCurrentCommand(target)
	if err != nil {
		return false, false, err
	}
	if !tmuxx.IsShell(paneCmd) {
		fmt.Fprintf(os.Stderr, "claude already running in %s (pane command %q); not relaunching\n", target, paneCmd)
		return false, false, nil
	}

	msg := substituteKickoff(cfg.KickoffMessage, title, branch, path)
	line := buildClaudeLaunchLine(cfg.ClaudeCommand, cfg.ClaudeFallback, msg)
	if err := tmuxx.SendKeysLiteral(target, line); err != nil {
		return false, false, err
	}
	if err := tmuxx.SendEnter(target); err != nil {
		return false, false, err
	}
	fmt.Fprintf(os.Stderr, "launched claude in %s\n", target)

	// Auto-accept Claude Code's folder-trust prompt if it appears. This is only
	// safe because `target` is a worktree grove itself created from the repo the
	// user invoked it in -- so trusting it is trusting the user's own code.
	// grove must NEVER generalize this into an "auto-accept any prompt"
	// mechanism: it acts solely on the exact trustPromptMarker below.
	trustAccepted = watchTrustPrompt(cfg, target, msg)
	return true, trustAccepted, nil
}

// watchTrustPrompt polls the claude window's pane for Claude Code's
// folder-trust prompt and auto-accepts it. It is best-effort: any tmux error is
// logged and ends the watch without failing the command. It returns whether it
// accepted the prompt. The watcher is disabled (a no-op, no captures) when
// trust_prompt_wait <= 0.
func watchTrustPrompt(cfg config.Config, target, kickoff string) bool {
	if cfg.TrustPromptWait <= 0 {
		return false
	}
	timeout := time.Duration(cfg.TrustPromptWait) * time.Second
	if trustPollTimeoutOverride > 0 {
		timeout = trustPollTimeoutOverride
	}
	deadline := time.Now().Add(timeout)

	for {
		pane, err := tmuxx.CapturePane(target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "could not read %s to check for the folder-trust prompt: %v\n", target, err)
			return false
		}
		// Trust is checked BEFORE readiness in every frame: if the trust prompt
		// is on screen we accept it no matter what else the pane shows.
		switch {
		case strings.Contains(pane, trustPromptMarker):
			// Positive, exact match: accept ONCE, then confirm it's gone (never
			// a second Enter).
			if err := tmuxx.SendEnter(target); err != nil {
				fmt.Fprintf(os.Stderr, "found the folder-trust prompt in %s but could not accept it: %v\n", target, err)
				return false
			}
			fmt.Fprintln(os.Stderr, "accepted claude folder-trust prompt")
			confirmTrustDismissed(target)
			return true
		case claudeSeemsReady(pane, kickoff):
			// Already past trust -- do not wait out the timeout.
			return false
		}
		if time.Now().After(deadline) {
			fmt.Fprintf(os.Stderr, "could not determine claude's folder-trust state in %s within %ds; leaving it to you (the kickoff still submits once trust is accepted)\n", target, cfg.TrustPromptWait)
			return false
		}
		time.Sleep(trustPollInterval)
	}
}

// confirmTrustDismissed polls briefly, after accepting the trust prompt, only
// to observe the prompt text disappear. It sends no keys; it exists so the
// stderr timeline reflects a settled state and never re-triggers acceptance.
func confirmTrustDismissed(target string) {
	deadline := time.Now().Add(trustPollInterval * 5)
	for time.Now().Before(deadline) {
		time.Sleep(trustPollInterval)
		pane, err := tmuxx.CapturePane(target)
		if err != nil || !strings.Contains(pane, trustPromptMarker) {
			return
		}
	}
}

// claudeSeemsReady reports whether the pane shows Claude Code already running
// (past any trust prompt): either Claude has echoed the kickoff into its own
// input/conversation view, or a bit of its running-UI chrome is present.
//
// It deliberately does NOT match the bare kickoff substring: the shell echoes
// the entire launch line (kickoff text included) the instant grove types it,
// long before Claude boots, so a bare-substring match would fire on grove's own
// echo and abandon the watch before the trust prompt ever appears.
func claudeSeemsReady(pane, kickoff string) bool {
	if m := kickoffEchoMarker(kickoff); m != "" && strings.Contains(pane, m) {
		return true
	}
	for _, m := range claudeReadyMarkers {
		if strings.Contains(pane, m) {
			return true
		}
	}
	return false
}

// kickoffEchoMarker returns the claudeInputMarker-prefixed leading slice of the
// kickoff that appears once Claude echoes the submitted message, or "" when the
// kickoff is too short to match safely. The input-marker prefix is what keeps
// this from matching the shell echo of the launch line (see claudeInputMarker).
func kickoffEchoMarker(kickoff string) string {
	k := strings.TrimSpace(kickoff)
	const minLen, maxLen = 8, 28
	if len(k) < minLen {
		return ""
	}
	if len(k) > maxLen {
		k = k[:maxLen]
	}
	return claudeInputMarker + k
}

// worktreeListEntry is one element of the --list --json array. session is the
// tmux session name when one is live, nil otherwise; session_active mirrors
// that as a bool; claude_running is true when the claude window's pane runs a
// non-shell command (i.e. Claude is busy) and false otherwise.
type worktreeListEntry struct {
	Title         string  `json:"title"`
	Branch        string  `json:"branch"`
	Path          string  `json:"path"`
	Session       *string `json:"session"`
	SessionActive bool    `json:"session_active"`
	ClaudeRunning bool    `json:"claude_running"`
}

// worktreeStatus is the tmux-derived, human-facing status of one worktree: the
// session column (session name or "-") and the claude column ("busy"/"idle"/"-").
type worktreeStatus struct {
	session       *string
	sessionActive bool
	claudeRunning bool
	sessionCol    string
	claudeCol     string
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
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	items, err := gitx.ListManagedWorktrees(root)
	if err != nil {
		return err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Title < items[j].Title })

	repoName := filepath.Base(root)
	// Probe tmux once: when it is absent, every worktree's session/claude
	// columns are "-"/null and the command still succeeds.
	tmuxAvail := tmuxx.Available()

	statuses := make([]worktreeStatus, len(items))
	for i, it := range items {
		statuses[i] = worktreeStatusFor(cfg, repoName, it.Title, tmuxAvail)
	}

	if useJSON {
		entries := make([]worktreeListEntry, len(items))
		for i, it := range items {
			st := statuses[i]
			entries[i] = worktreeListEntry{
				Title:         it.Title,
				Branch:        it.Branch,
				Path:          it.Path,
				Session:       st.session,
				SessionActive: st.sessionActive,
				ClaudeRunning: st.claudeRunning,
			}
		}
		return json.NewEncoder(os.Stdout).Encode(entries)
	}

	if len(items) == 0 {
		fmt.Fprintln(os.Stderr, "no worktrees")
		return nil
	}
	for i, it := range items {
		st := statuses[i]
		fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%s\t%s\n", it.Title, it.Branch, it.Path, st.sessionCol, st.claudeCol)
	}
	return nil
}

// worktreeStatusFor derives the tmux status of one worktree by its session
// name (session_prefix + repo + "-" + title). When tmux is unavailable or the
// session is not live, the columns are "-"/null. When live, the claude column
// reflects the configured claude window's pane: "busy" for a non-shell command,
// "idle" for a shell (or when the window/pane cannot be probed).
func worktreeStatusFor(cfg config.Config, repoName, title string, tmuxAvail bool) worktreeStatus {
	st := worktreeStatus{sessionCol: "-", claudeCol: "-"}
	if !tmuxAvail {
		return st
	}
	session := cfg.SessionPrefix + repoName + "-" + title
	if !tmuxx.SessionExists(session) {
		return st
	}
	st.sessionActive = true
	s := session
	st.session = &s
	st.sessionCol = session

	// A live session: report the claude window's busy/idle state. Any probe
	// error (e.g. a missing claude window) is treated as idle -- the session
	// is up but nothing is running that we can see.
	st.claudeCol = "idle"
	target := session + ":" + cfg.ClaudeWindow
	if paneCmd, err := tmuxx.PaneCurrentCommand(target); err == nil && !tmuxx.IsShell(paneCmd) {
		st.claudeRunning = true
		st.claudeCol = "busy"
	}
	return st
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

// worktreeRemoveResult is the --rm --json payload. removed is always true when
// it is emitted (the command exits nonzero if the worktree removal itself
// failed, so a JSON result implies removal succeeded); session_killed and
// branch_deleted report the outcome of the best-effort follow-up steps.
type worktreeRemoveResult struct {
	Path          string `json:"path"`
	Removed       bool   `json:"removed"`
	SessionKilled bool   `json:"session_killed"`
	BranchDeleted bool   `json:"branch_deleted"`
}

// runWorktreeRemove surgically tears down one grove-managed worktree: it
// removes only the registered worktree dir (validated against git's own
// worktree list, never an arbitrary path), kills only the exact tmux session,
// and deletes only the exact branch. Only a failure of the worktree removal
// itself fails the command; a surviving session or branch is reported on
// stderr but still exits 0, so partial completion is honest.
func runWorktreeRemove(title string, force, useJSON bool) error {
	if err := gitx.ValidateSlug(title); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Resolve placement/naming off the MAIN repo root, exactly as --new does,
	// so --rm follows the same repo-prefixed dir/session/branch scheme.
	root, err := gitx.MainRepoRoot()
	if err != nil {
		return err
	}
	repoName := filepath.Base(root)
	worktreeDir := filepath.Join(root, ".worktrees", repoName+"-"+title)
	session := cfg.SessionPrefix + repoName + "-" + title

	// Never rm an arbitrary path: the dir must be a registered worktree.
	registered, err := gitx.IsRegisteredWorktree(root, worktreeDir)
	if err != nil {
		return err
	}
	if !registered {
		return fmt.Errorf("no grove-managed worktree registered at %s", worktreeDir)
	}

	// Delete the branch the worktree is ACTUALLY on (from git's own record),
	// not a convention-derived name -- the user may have re-branched it. Fall
	// back to branch_prefix+title only when git reports no branch (detached).
	branch := cfg.BranchPrefix + title
	if actual, err := gitx.WorktreeBranch(root, worktreeDir); err == nil && actual != "" {
		branch = actual
	}

	// (1)+(2) Remove the worktree. git enforces the dirty-tree refusal; --force
	// maps to `git worktree remove --force`. This is the only step whose
	// failure fails the whole command.
	if err := gitx.RemoveWorktree(root, worktreeDir, force); err != nil {
		return fmt.Errorf("removing worktree %s: %v", worktreeDir, err)
	}
	fmt.Fprintf(os.Stderr, "removed worktree at %s\n", worktreeDir)

	// (3) Kill the tmux session by exact name, only if it exists.
	sessionKilled := false
	switch {
	case !tmuxx.Available():
		fmt.Fprintf(os.Stderr, "tmux not found; leaving any session %s in place\n", session)
	case !tmuxx.SessionExists(session):
		fmt.Fprintf(os.Stderr, "no tmux session %s to kill\n", session)
	default:
		if err := tmuxx.KillSession(session); err != nil {
			fmt.Fprintf(os.Stderr, "worktree removed, but tmux session %s could not be killed: %v\n", session, err)
		} else {
			sessionKilled = true
			fmt.Fprintf(os.Stderr, "killed tmux session %s\n", session)
		}
	}

	// (4) Delete the branch (merged-only unless --force). If it survives (not
	// merged without --force, or checked out elsewhere), report it but do not
	// fail: the worktree (and session) are already gone.
	branchDeleted := false
	if err := gitx.DeleteBranch(root, branch, force); err != nil {
		fmt.Fprintf(os.Stderr, "worktree removed, but branch %s kept: %v\n", branch, err)
	} else {
		branchDeleted = true
		fmt.Fprintf(os.Stderr, "deleted branch %s\n", branch)
	}

	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&worktreeRemoveResult{
			Path:          worktreeDir,
			Removed:       true,
			SessionKilled: sessionKilled,
			BranchDeleted: branchDeleted,
		})
	}

	fmt.Fprintln(os.Stdout, worktreeDir)
	return nil
}
