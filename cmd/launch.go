package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sifatulrabbi/grove/internal/agent"
	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/fleet"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/internal/workflow"
	"github.com/spf13/cobra"
)

func newLaunchCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   `launch AGENT [with COMMAND] [on TARGET] [at PROFILE] [to "MESSAGE"]`,
		Short: "Launch an explicitly selected agent in an existing workspace",
		Example: `  grove launch codex on fix-auth
  grove launch opencode with "opencode run" on fix-auth
  grove launch codex on fix-auth to "implement the fix"`,
		Args: cobra.MinimumNArgs(1),
		RunE: runLaunch,
	}
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout")
	return c
}

func runLaunch(cmd *cobra.Command, args []string) error {
	agentName := args[0]
	if err := agent.ValidateName(agentName); err != nil {
		return err
	}
	values, err := parseKeywordArgs("launch", args[1:],
		keywordSpec{Name: "with", ValueName: "command"},
		keywordSpec{Name: "on", ValueName: "target"},
		keywordSpec{Name: "at", ValueName: "profile"},
		keywordSpec{Name: "to", ValueName: "message"},
	)
	if err != nil {
		return err
	}
	message := values["to"]
	if _, explicit := values["to"]; explicit && strings.TrimSpace(message) == "" {
		return fmt.Errorf(`launch: "to" MESSAGE must not be blank`)
	}
	command := ""
	if value, explicit := values["with"]; explicit {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf(`launch: "with" COMMAND must not be blank`)
		}
		command = value
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	tmux := tmuxx.DefaultClient()
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	rows, err := fleet.ScanWithOptions(cfg, cwd, fleet.ScanOptions{Tmux: tmux})
	if err != nil {
		return err
	}
	var target fleet.Target
	if name := values["on"]; name != "" {
		target, err = fleet.ResolveTarget(cfg, rows, name, values["at"], cwd)
	} else {
		if values["at"] != "" {
			return fmt.Errorf(`launch: "at" requires an explicit "on" target`)
		}
		target, err = inferCurrentTarget(cfg, rows, cwd)
	}
	if err != nil {
		return err
	}
	if !tmux.Available() {
		return fmt.Errorf("tmux is required to launch an agent")
	}
	preparedSession, err := workflow.PrepareSession(workflow.SessionOptions{
		Name: target.Session, WorkingDir: target.Path,
		Windows: target.Profile.TmuxWindows, Err: os.Stderr, Tmux: tmux,
	})
	if err != nil {
		return err
	}
	if preparedSession.Name == "" {
		return fmt.Errorf("tmux is required to launch an agent")
	}
	result, err := agent.Launch(agent.Options{
		Agent: agentName, Command: command, Message: message, Session: target.Session,
		WorkingDir: target.Path, Err: os.Stderr, Tmux: tmux,
	})
	if err != nil {
		return err
	}
	useJSON, _ := cmd.Flags().GetBool("json")
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintf(os.Stdout, "%s:%s\n", result.Session, result.Window)
	return nil
}

func inferCurrentTarget(cfg config.Config, rows []fleet.Row, cwd string) (fleet.Target, error) {
	cleanCWD, err := filepath.Abs(cwd)
	if err != nil {
		cleanCWD = filepath.Clean(cwd)
	}
	best := -1
	var match *fleet.Row
	for i := range rows {
		path, err := filepath.Abs(rows[i].Path)
		if err != nil {
			path = filepath.Clean(rows[i].Path)
		}
		rel, err := filepath.Rel(path, cleanCWD)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if len(path) > best {
			best = len(path)
			match = &rows[i]
		}
	}
	if match == nil {
		return fleet.Target{}, fmt.Errorf(`launch: cannot infer a Grove workspace here; use "on TARGET"`)
	}
	return fleet.Target{
		Profile: cfg.Profiles[match.Profile], Repo: match.Repo, Title: match.Title,
		Path: match.Path, Session: match.ExpectedSession,
	}, nil
}
