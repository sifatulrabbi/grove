package cmd

import (
	"fmt"
	"os"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/fleet"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/internal/workflow"
	"github.com/spf13/cobra"
)

func newOpenCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "open NAME [at PROFILE]",
		Short: "Open a project's or task's tmux session",
		Args:  cobra.MinimumNArgs(1),
		RunE:  runOpen,
	}
}

func runOpen(_ *cobra.Command, args []string) error {
	values, err := parseKeywordArgs("open", args[1:], keywordSpec{Name: "at", ValueName: "profile"})
	if err != nil {
		return err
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
	target, err := fleet.ResolveTarget(cfg, rows, args[0], values["at"], cwd)
	if err != nil {
		return err
	}
	if !tmux.Available() {
		return tmuxx.ErrNotInstalled
	}
	result, err := workflow.PrepareSession(workflow.SessionOptions{
		Name: target.Session, WorkingDir: target.Path, Windows: target.Profile.TmuxWindows, Err: os.Stderr, Tmux: tmux,
	})
	if err != nil {
		return err
	}
	if result.Name == "" {
		return tmuxx.ErrNotInstalled
	}
	fmt.Fprintf(os.Stderr, "opening tmux session %s\n", target.Session)
	mode := tmuxx.Attach
	if os.Getenv("TMUX") != "" {
		mode = tmuxx.SwitchClient
	}
	return tmux.OpenSession(target.Session, mode, os.Stdin, os.Stdout, os.Stderr)
}
