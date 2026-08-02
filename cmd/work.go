package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/internal/workflow"
	"github.com/spf13/cobra"
)

func newWorkCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "work [on] TASK [to GOAL] [at PROFILE]",
		Short: "Prepare or reopen a task worktree",
		Long: "Create or reuse the conventional task branch, or fetch and adopt an exact\n" +
			"existing branch with --branch. Explicit branches are never created when missing.\n" +
			"Use --dry-run to inspect resolved changes without mutating Git, files, or tmux.\n" +
			"This command never launches an agent; use grove launch separately.",
		Args: cobra.MinimumNArgs(1),
		RunE: runWork,
	}
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout")
	c.Flags().String("branch", "", "adopt an existing local or upstream branch")
	c.Flags().Bool("force-new-branch", false, "create the conventional branch despite same-leaf candidates")
	c.Flags().Bool("dry-run", false, "show the planned workspace changes without applying them")
	return c
}

type workResult struct {
	Path              string                     `json:"path"`
	Branch            string                     `json:"branch"`
	BranchDisposition workflow.BranchDisposition `json:"branch_disposition"`
	SourceRef         string                     `json:"source_ref,omitempty"`
	Commit            string                     `json:"commit,omitempty"`
	Fetched           bool                       `json:"fetched"`
	FastForwarded     bool                       `json:"fast_forwarded"`
	Created           bool                       `json:"created"`
	Session           *string                    `json:"session"`
	SessionCreated    bool                       `json:"session_created"`
	WindowsCreated    []string                   `json:"windows_created"`
	HandoffSeeded     bool                       `json:"handoff_seeded"`
	Profile           string                     `json:"profile"`
}

func runWork(cmd *cobra.Command, args []string) error {
	task, tail, err := parseWorkArgs(args)
	if err != nil {
		return err
	}
	values, err := parseKeywordArgs("work", tail,
		keywordSpec{Name: "to", ValueName: "goal"},
		keywordSpec{Name: "at", ValueName: "profile"},
	)
	if err != nil {
		return err
	}

	root, err := gitx.MainRepoRoot()
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	profile := cfg.Resolve(root)
	if selected, given := values["at"]; given {
		var ok bool
		profile, ok = cfg.Profiles[selected]
		if !ok {
			return fmt.Errorf("unknown profile %q", selected)
		}
	}

	goal, goalGiven := values["to"]
	branch, _ := cmd.Flags().GetString("branch")
	forceNewBranch, _ := cmd.Flags().GetBool("force-new-branch")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	if branch != "" && forceNewBranch {
		return fmt.Errorf("--branch and --force-new-branch are mutually exclusive")
	}
	options := workflow.CreateWorktreeOptions{
		Title: task, UseTmux: true, GoalGiven: goalGiven, Goal: goal,
		Branch: branch, GuardCollisions: true, ForceNewBranch: forceNewBranch,
	}
	engine := workflow.NewEngine(os.Stderr)
	engine.Tmux = tmuxx.DefaultClient()
	if dryRun {
		plan, err := engine.PlanWorktree(profileWorktreeSettings(profile), options)
		if err != nil {
			emitWorkErrorJSON(cmd, err)
			return err
		}
		useJSON, _ := cmd.Flags().GetBool("json")
		if useJSON {
			return json.NewEncoder(os.Stdout).Encode(&plan)
		}
		writeWorkPlan(plan)
		return nil
	}
	prepared, err := engine.CreateWorktree(profileWorktreeSettings(profile), options)
	if err != nil {
		emitWorkErrorJSON(cmd, err)
		return err
	}
	result := workResult{
		Path: prepared.Path, Branch: prepared.Branch, Created: prepared.Created,
		BranchDisposition: prepared.Disposition, SourceRef: prepared.SourceRef,
		Commit: prepared.Commit, Fetched: prepared.Fetched, FastForwarded: prepared.FastForwarded,
		Session: prepared.Session, SessionCreated: prepared.SessionCreated,
		WindowsCreated: prepared.WindowsCreated,
		HandoffSeeded:  prepared.HandoffSeeded, Profile: profile.Name,
	}
	useJSON, _ := cmd.Flags().GetBool("json")
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintln(os.Stdout, result.Path)
	return nil
}

func emitWorkErrorJSON(cmd *cobra.Command, err error) {
	useJSON, _ := cmd.Flags().GetBool("json")
	var actionable *workflow.ActionableError
	if useJSON && errors.As(err, &actionable) {
		_ = json.NewEncoder(os.Stdout).Encode(actionable)
	}
}

func writeWorkPlan(plan workflow.WorktreePlan) {
	fmt.Fprintf(os.Stdout, "action: %s\npath: %s\nbranch: %s (%s)\n", plan.Action, plan.Path, plan.Branch, plan.BranchDisposition)
	if plan.SourceRef != "" {
		fmt.Fprintf(os.Stdout, "upstream: %s\n", plan.SourceRef)
	}
	if plan.Commit != "" {
		fmt.Fprintf(os.Stdout, "commit: %s\n", plan.Commit)
	}
	fmt.Fprintf(os.Stdout, "fetch: %t\nfast-forward: %t\n", plan.WouldFetch, plan.WouldFastForward)
	fmt.Fprintf(os.Stdout, "copy files: %v\ncreate dirs: %v\n", plan.CopyFiles, plan.CreateDirs)
	fmt.Fprintf(os.Stdout, "session: %s\nwindows: %v\n", plan.Session, plan.Windows)
	fmt.Fprintf(os.Stdout, "seed handoff: %t\n", plan.HandoffSeeded)
}

func parseWorkArgs(args []string) (task string, tail []string, err error) {
	if len(args) == 0 {
		return "", nil, fmt.Errorf("work: missing task")
	}
	if args[0] != "on" {
		return args[0], args[1:], nil
	}
	if len(args) == 1 {
		return "", nil, fmt.Errorf("work: missing task after %q", "on")
	}
	return args[1], args[2:], nil
}

func profileWorktreeSettings(profile config.Profile) workflow.WorktreeSettings {
	return workflow.WorktreeSettings{
		BranchPrefix: profile.BranchPrefix, CopyPatterns: profile.CopyPatterns,
		CreateDirs: profile.CreateDirs, SessionPrefix: profile.SessionPrefix,
		TmuxWindows: profile.TmuxWindows,
	}
}
