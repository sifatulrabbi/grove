package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/fleet"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "list",
		Short: "Show projects, worktrees, sessions, and agents",
		Args:  cobra.NoArgs,
		RunE:  runList,
	}
	c.Flags().Bool("json", false, "print the fleet as JSON")
	c.Flags().Bool("current", false, "show only the current repository and its managed worktrees")
	return c
}

func runList(cmd *cobra.Command, _ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	currentOnly, _ := cmd.Flags().GetBool("current")
	rows, err := fleet.ScanWithOptions(cfg, cwd, fleet.ScanOptions{CurrentOnly: currentOnly, Tmux: tmuxx.DefaultClient()})
	if err != nil {
		return err
	}
	useJSON, _ := cmd.Flags().GetBool("json")
	if useJSON {
		if rows == nil {
			rows = []fleet.Row{}
		}
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stdout, "No projects or worktrees found.")
		return nil
	}
	for i, row := range rows {
		title, branch, session := "-", "-", "-"
		if row.Title != nil {
			title = *row.Title
		}
		if row.Branch != nil {
			branch = *row.Branch
		}
		if row.Session != nil {
			session = *row.Session
		}
		if i > 0 {
			fmt.Fprintln(os.Stdout)
		}
		if row.Title == nil {
			fmt.Fprintf(os.Stdout, "Project: %s\n", row.Repo)
		} else {
			fmt.Fprintf(os.Stdout, "Worktree: %s / %s\n", row.Repo, title)
		}
		fmt.Fprintf(os.Stdout, "  Profile: %s\n", row.Profile)
		if row.Title != nil {
			fmt.Fprintf(os.Stdout, "  Branch: %s\n", branch)
		}
		fmt.Fprintf(os.Stdout, "  Path: %s\n  Session: %s\n  Agents: %s\n", row.Path, session, formatAgents(row.Agents))
	}
	return nil
}

func formatAgents(agents []fleet.Agent) string {
	if len(agents) == 0 {
		return "-"
	}
	parts := make([]string, len(agents))
	for i, agent := range agents {
		state := "idle"
		if agent.Running {
			state = "busy"
		}
		parts[i] = agent.Name + ":" + state
	}
	return strings.Join(parts, ",")
}
