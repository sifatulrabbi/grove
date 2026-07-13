package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/spf13/cobra"
)

type resolvedConfigResult struct {
	ConfigPath    string          `json:"config_path"`
	Profile       string          `json:"profile"`
	Root          string          `json:"root"`
	BranchPrefix  string          `json:"branch_prefix"`
	CopyPatterns  []string        `json:"copy_patterns"`
	CreateDirs    []string        `json:"create_dirs"`
	SessionPrefix string          `json:"session_prefix"`
	TmuxWindows   []string        `json:"tmux_windows"`
	Publish       resolvedPublish `json:"publish"`
}

type resolvedPublish struct {
	Owner      string `json:"owner"`
	Visibility string `json:"visibility"`
}

func newConfigCmd() *cobra.Command {
	c := &cobra.Command{Use: "config", Short: "Inspect Grove's resolved configuration"}
	c.AddCommand(newConfigShowCmd())
	return c
}

func newConfigShowCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "show [at PROFILE]",
		Short: "Show the effective workspace profile",
		Args:  cobra.ArbitraryArgs,
		RunE:  runConfigShow,
	}
	c.Flags().Bool("json", false, "emit machine-readable JSON")
	return c
}

func runConfigShow(cmd *cobra.Command, args []string) error {
	values, err := parseKeywordArgs("config show", args, keywordSpec{Name: "at", ValueName: "profile"})
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	profile := cfg.Profiles[cfg.DefaultProfile]
	if selected := values["at"]; selected != "" {
		var ok bool
		profile, ok = cfg.Profiles[selected]
		if !ok {
			return fmt.Errorf("unknown profile %q", selected)
		}
	} else if cwd, err := os.Getwd(); err == nil {
		if root, err := gitx.MainRepoRootAt(cwd); err == nil {
			profile = cfg.Resolve(root)
		}
	}
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	result := resolvedConfigResult{
		ConfigPath: path, Profile: profile.Name, Root: profile.Root,
		BranchPrefix: profile.BranchPrefix, CopyPatterns: append([]string{}, profile.CopyPatterns...),
		CreateDirs: append([]string{}, profile.CreateDirs...), SessionPrefix: profile.SessionPrefix,
		TmuxWindows: append([]string{}, profile.TmuxWindows...),
		Publish:     resolvedPublish{Owner: profile.Publish.Owner, Visibility: profile.Publish.Visibility},
	}
	useJSON, _ := cmd.Flags().GetBool("json")
	if useJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(&result)
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "config: %s\nprofile: %s\nroot: %s\n", result.ConfigPath, result.Profile, result.Root)
	fmt.Fprintf(out, "branch prefix: %s\ncopy patterns: %s\n", result.BranchPrefix, strings.Join(result.CopyPatterns, ", "))
	fmt.Fprintf(out, "create dirs: %s\nsession prefix: %s\ntmux windows: %s\n", strings.Join(result.CreateDirs, ", "), result.SessionPrefix, strings.Join(result.TmuxWindows, ", "))
	owner := result.Publish.Owner
	if owner == "" {
		owner = "authenticated gh account"
	}
	fmt.Fprintf(out, "publish: %s (%s)\n", owner, result.Publish.Visibility)
	return nil
}
