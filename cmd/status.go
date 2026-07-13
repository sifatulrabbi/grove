package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/fleet"
	"github.com/spf13/cobra"
)

func newStatusCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "status",
		Short: "Show projects, worktrees, sessions, and agents",
		Args:  cobra.NoArgs,
		RunE:  runStatus,
	}
	c.Flags().Bool("json", false, "print the fleet as JSON")
	return c
}

func runStatus(cmd *cobra.Command, _ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	rows, err := fleet.Scan(cfg, cwd)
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
	fmt.Fprintln(os.Stdout, "PROFILE\tREPOSITORY\tTASK\tBRANCH\tPATH\tSESSION\tAGENTS")
	for _, row := range rows {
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
		fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			row.Profile, row.Repo, title, branch, row.Path, session, formatAgents(row.Agents))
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
