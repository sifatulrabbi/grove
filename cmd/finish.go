package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/internal/workflow"
	"github.com/spf13/cobra"
)

func newFinishCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "finish TASK",
		Short: "Safely remove a finished task workspace",
		Long: "Remove a task worktree and its exact tmux session. Grove deletes the branch\n" +
			"only when repository-local provenance proves Grove created that exact branch.\n" +
			"Without --force, Grove refuses while an agent-* window is busy.",
		Args: cobra.ExactArgs(1),
		RunE: runFinish,
	}
	c.Flags().Bool("force", false, "remove despite busy agents, dirty files, or an unmerged branch")
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout")
	return c
}

func runFinish(cmd *cobra.Command, args []string) error {
	task := args[0]
	if err := gitx.ValidateSlug(task); err != nil {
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
	tmux := tmuxx.DefaultClient()
	force, _ := cmd.Flags().GetBool("force")
	session := tmuxx.NormalizeSessionName(profile.SessionPrefix + filepath.Base(root) + "-" + task)
	if !force {
		busy, err := busyAgentWindows(tmux, session)
		if err != nil {
			return err
		}
		if len(busy) > 0 {
			return fmt.Errorf("task %q still has busy agent windows (%s); stop them or use --force", task, strings.Join(busy, ", "))
		}
	}

	engine := workflow.NewEngine(os.Stderr)
	engine.Tmux = tmux
	result, err := engine.RemoveWorktree(profileWorktreeSettings(profile), workflow.RemoveWorktreeOptions{
		Title: task, Force: force,
	})
	if err != nil {
		return err
	}
	useJSON, _ := cmd.Flags().GetBool("json")
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintln(os.Stdout, result.Path)
	return nil
}

func busyAgentWindows(tmux tmuxx.Client, session string) ([]string, error) {
	if !tmux.Available() || !tmux.SessionExists(session) {
		return nil, nil
	}
	windows, err := tmux.ListWindows(session)
	if err != nil {
		return nil, err
	}
	busy := make([]string, 0)
	for _, window := range windows {
		if !strings.HasPrefix(window, "agent-") {
			continue
		}
		command, err := tmux.PaneCurrentCommand(session + ":" + window)
		if err != nil {
			return nil, fmt.Errorf("cannot determine whether %s:%s is busy: %v", session, window, err)
		}
		if !tmuxx.IsShell(command) {
			busy = append(busy, window)
		}
	}
	sort.Strings(busy)
	return busy, nil
}
