// Package cmd wires up grove's cobra command tree.
package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = newRootCmd()

// newRootCmd builds a fresh copy of grove's command tree. Production code
// uses the single package-level rootCmd; tests call this directly so each
// test case gets an isolated *cobra.Command with pristine flag state
// (cobra/pflag do not reset a flag's "Changed" bit between repeated
// Execute() calls on a reused command, which makes reusing one instance
// across test cases unsafe).
func newRootCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "grove",
		Short: "Prepare project workspaces, worktrees, tmux sessions, and agents",
		Long: "grove is a personal dev-workflow CLI.\n\n" +
			"  grove new NAME at PROFILE   create and prepare a project workspace\n" +
			"  grove work on TASK          create or adopt a task branch and workspace\n" +
			"  grove launch AGENT ...      explicitly launch an agent in a workspace\n" +
			"  grove status                show the project and worktree fleet\n" +
			"  grove config show           inspect resolved workspace configuration\n" +
			"  grove usage                 show the complete usage guide\n" +
			"  grove skill install         install grove's agent skill",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	c.AddCommand(newNewCmd())
	c.AddCommand(newWorkCmd())
	c.AddCommand(newLaunchCmd())
	c.AddCommand(newStatusCmd())
	c.AddCommand(newOpenCmd())
	c.AddCommand(newFinishCmd())
	c.AddCommand(newPublishCmd())
	c.AddCommand(newDoctorCmd())
	c.AddCommand(newConfigCmd())
	c.AddCommand(newUsageCmd())
	c.AddCommand(newWorktreeCmd())
	c.AddCommand(newSkillCmd())
	return c
}

// Execute runs the root command and maps any error to a friendly one-liner on
// stderr with exit code 1.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "grove: "+err.Error())
		os.Exit(1)
	}
}
