package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sifatulrabbi/grove/skills"
	"github.com/spf13/cobra"
)

// newSkillCmd builds a fresh "skill" parent subcommand. It has no behavior of
// its own beyond dispatching to its children (currently just "install"), but
// exists as a parent so future skill-related verbs (e.g. "grove skill
// update") have somewhere to live. See newRootCmd for why this is a
// constructor rather than a package-level *cobra.Command.
func newSkillCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "skill",
		Short: "Manage grove's bundled agent skill",
		Long: "Manage the Claude Code / agent skill grove ships with itself.\n\n" +
			"  grove skill install    install the skill for Claude Code and other agents",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return errors.New("missing subcommand: try 'grove skill install'")
		},
	}
	c.AddCommand(newSkillInstallCmd())
	return c
}

// newSkillInstallCmd builds a fresh "skill install" subcommand.
func newSkillInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Install grove's agent skill for Claude Code and other agents",
		Long: "Write grove's bundled SKILL.md (embedded in the binary, so this works\n" +
			"even for a go-install-only checkout) to both well-known skill\n" +
			"directories:\n\n" +
			"  ~/.claude/skills/grove/SKILL.md   (Claude Code)\n" +
			"  ~/.agents/skills/grove/SKILL.md   (other agents)\n\n" +
			"Missing parent directories are created. The embedded content is always\n" +
			"the source of truth: a target whose content already matches is left\n" +
			"untouched (reported as up to date), and any other target is\n" +
			"(re)written -- this is how skill updates propagate when grove itself is\n" +
			"upgraded. The Claude Code target is installed first, then the other\n" +
			"agents target.",
		Args: cobra.NoArgs,
		RunE: runSkillInstall,
	}
}

func runSkillInstall(cmd *cobra.Command, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("cannot determine home directory: %v", err)
	}

	targets := []string{
		filepath.Join(home, ".claude", "skills", "grove", "SKILL.md"),
		filepath.Join(home, ".agents", "skills", "grove", "SKILL.md"),
	}

	for _, target := range targets {
		if err := installSkillFile(target, skills.GroveSkillMD); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, target)
	}
	return nil
}

// installSkillFile writes content to target, creating any missing parent
// directories first. If target already exists with identical content, the
// write is skipped entirely (reported as up to date on stderr); otherwise
// content is (over)written and the outcome (installed vs. updated) is
// reported on stderr. Mode 0644 matches other grove-written files (e.g.
// runNew's README.md).
func installSkillFile(target string, content []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %v", dir, err)
	}

	existing, err := os.ReadFile(target)
	switch {
	case err == nil:
		if bytes.Equal(existing, content) {
			fmt.Fprintf(os.Stderr, "skill up to date: %s\n", target)
			return nil
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return fmt.Errorf("cannot write %s: %v", target, err)
		}
		fmt.Fprintf(os.Stderr, "updated skill: %s\n", target)
		return nil
	case os.IsNotExist(err):
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return fmt.Errorf("cannot write %s: %v", target, err)
		}
		fmt.Fprintf(os.Stderr, "installed skill: %s\n", target)
		return nil
	default:
		return fmt.Errorf("cannot read %s: %v", target, err)
	}
}
