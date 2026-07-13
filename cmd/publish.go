package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/ghx"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/spf13/cobra"
)

type publishResult struct {
	Repo          string `json:"repo"`
	URL           string `json:"url"`
	Private       bool   `json:"private"`
	InitialCommit bool   `json:"initial_commit"`
	Pushed        bool   `json:"pushed"`
}

func newPublishCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "publish",
		Short: "Create a GitHub remote for the current local project",
		Args:  cobra.NoArgs,
		RunE:  runPublish,
	}
	c.Flags().Bool("public", false, "override the profile and create a public repository")
	c.Flags().Bool("private", false, "override the profile and create a private repository")
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout")
	return c
}

func runPublish(cmd *cobra.Command, _ []string) error {
	public, _ := cmd.Flags().GetBool("public")
	private, _ := cmd.Flags().GetBool("private")
	useJSON, _ := cmd.Flags().GetBool("json")
	if public && private {
		return fmt.Errorf("--public and --private are mutually exclusive")
	}

	root, err := gitx.MainRepoRoot()
	if err != nil {
		return err
	}
	if url, exists, err := gitx.RemoteURL(root, "origin"); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("origin already exists at %s; grove publish only bootstraps new remotes", url)
	}
	if !ghx.Available() {
		return fmt.Errorf("gh is required to publish; install and authenticate the GitHub CLI")
	}
	if err := ghx.AuthStatus(); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	profile := cfg.Resolve(root)
	visibility := profile.Publish.Visibility
	if public {
		visibility = config.VisibilityPublic
	}
	if private {
		visibility = config.VisibilityPrivate
	}
	name := filepath.Base(root)
	target := name
	if profile.Publish.Owner != "" {
		target = profile.Publish.Owner + "/" + name
	}
	fmt.Fprintf(os.Stderr, "publishing %s as %s\n", target, visibility)

	hasCommits, err := gitx.HasCommits(root)
	if err != nil {
		return err
	}
	initialCommit := !hasCommits
	if initialCommit {
		if err := gitx.AddAllAndCommit(root, "Initial commit"); err != nil {
			return fmt.Errorf("creating initial commit: %v", err)
		}
	}
	url, err := ghx.RepoCreate(root, target, visibility)
	if err != nil {
		return err
	}
	result := publishResult{
		Repo: target, URL: url, Private: visibility == config.VisibilityPrivate,
		InitialCommit: initialCommit, Pushed: true,
	}
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintln(os.Stdout, url)
	return nil
}
