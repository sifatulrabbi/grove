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
	"github.com/sifatulrabbi/grove/internal/scaffold"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/internal/workflow"
	"github.com/spf13/cobra"
)

const workSentinel = "default"

func newNewCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "new NAME at PROFILE [with TEMPLATE] [to GOAL]",
		Short: "Create and prepare a new project workspace",
		Long: "Create a project repository and, when using the sentence-style grammar,\n" +
			"apply a template and prepare its detached tmux workspace. Agent launching is\n" +
			"always a separate grove launch command.\n\n" +
			"The legacy --work[=<company>] spelling remains scaffold-only for compatibility.",
		Args: cobra.MinimumNArgs(1),
		RunE: runNew,
	}
	c.Flags().String("work", "", "legacy: create under work_dir/<company>/repos")
	c.Flags().Lookup("work").NoOptDefVal = workSentinel
	c.Flags().Bool("json", false, "emit machine-readable JSON on stdout")
	return c
}

func runNew(cmd *cobra.Command, args []string) error {
	useJSON, _ := cmd.Flags().GetBool("json")
	workGiven := cmd.Flags().Changed("work")

	// The explicit legacy --work spelling retains its original scaffold-only
	// behavior. The v2 grammar always requires `at PROFILE`, so project
	// placement is visible in every new-project invocation.
	if workGiven {
		if len(args) != 1 {
			return fmt.Errorf("--work cannot be combined with at, with, or to")
		}
		if useJSON {
			return fmt.Errorf("--json cannot be combined with the legacy --work spelling")
		}
		return runLegacyNew(args[0], cmd)
	}
	return runPreparedNew(args[0], args[1:], useJSON)
}

func runLegacyNew(name string, cmd *cobra.Command) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	base := cfg.ProjectsDir
	if cmd.Flags().Changed("work") {
		company, _ := cmd.Flags().GetString("work")
		if company == workSentinel {
			company = cfg.DefaultCompany
		}
		if company == "" {
			return fmt.Errorf("--work needs a company: pass --work=<company> or set default_company in config")
		}
		base = filepath.Join(cfg.WorkDir, company, "repos")
	}
	target := filepath.Join(base, name)
	if err := createProjectRepository(target); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "created project at %s\n", target)
	fmt.Fprintln(os.Stdout, target)
	return nil
}

type preparedNewResult struct {
	Path           string   `json:"path"`
	Profile        string   `json:"profile"`
	Template       *string  `json:"template"`
	StepsRun       int      `json:"steps_run"`
	HandoffSeeded  bool     `json:"handoff_seeded"`
	Session        *string  `json:"session"`
	SessionCreated bool     `json:"session_created"`
	WindowsStarted []string `json:"windows_started"`
}

func runPreparedNew(name string, tail []string, useJSON bool) error {
	tmux := tmuxx.DefaultClient()
	if err := gitx.ValidateSlug(name); err != nil {
		return err
	}
	values, err := parseKeywordArgs("new", tail,
		keywordSpec{Name: "at", ValueName: "profile"},
		keywordSpec{Name: "with", ValueName: "template"},
		keywordSpec{Name: "to", ValueName: "goal"},
	)
	if err != nil {
		return err
	}
	profileName, given := values["at"]
	if !given || profileName == "" {
		return fmt.Errorf(`new: "at PROFILE" is required`)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	profile, ok := cfg.Profiles[profileName]
	if !ok {
		return fmt.Errorf("unknown profile %q", profileName)
	}

	var templateName *string
	template := config.Template{}
	if selected, given := values["with"]; given {
		configured, ok := cfg.Templates[selected]
		if !ok {
			return fmt.Errorf("unknown template %q", selected)
		}
		template = configured
		templateName = &selected
	}

	target := filepath.Join(profile.Root, name)
	if err := createProjectRepository(target); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "created project at %s\n", target)

	scaffoldResult, err := scaffold.Run(template, name, target, os.Stderr)
	if err != nil {
		return err
	}
	for _, dir := range profile.CreateDirs {
		if err := os.MkdirAll(filepath.Join(target, dir), 0o755); err != nil {
			return fmt.Errorf("cannot create %s: %v", dir, err)
		}
	}

	engine := workflow.NewEngine(os.Stderr)
	handoffSeeded := false
	if goal, given := values["to"]; given {
		handoffSeeded, err = engine.SeedHandoff(target, goal)
		if err != nil {
			return err
		}
	}

	sessionResult, err := workflow.PrepareSession(workflow.SessionOptions{
		Name:       tmuxx.NormalizeSessionName(profile.SessionPrefix + name),
		WorkingDir: target,
		Windows:    profile.TmuxWindows,
		Err:        os.Stderr,
		Tmux:       tmux,
	})
	if err != nil {
		return err
	}
	var session *string
	if sessionResult.Name != "" {
		s := sessionResult.Name
		session = &s
	}
	windowsStarted := []string{}
	if session != nil && len(template.Windows) > 0 {
		windowsStarted, err = startTemplateWindows(tmux, *session, name, target, template.Windows)
		if err != nil {
			return err
		}
	}

	result := preparedNewResult{
		Path: target, Profile: profileName, Template: templateName,
		StepsRun: len(scaffoldResult.Steps), HandoffSeeded: handoffSeeded,
		Session: session, SessionCreated: sessionResult.Created,
		WindowsStarted: windowsStarted,
	}
	if useJSON {
		return json.NewEncoder(os.Stdout).Encode(&result)
	}
	fmt.Fprintln(os.Stdout, target)
	return nil
}

func createProjectRepository(target string) error {
	if info, err := os.Stat(target); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", target)
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s already exists and is not empty", target)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %v", target, err)
	}
	if err := gitx.Init(target); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, "README.md"), []byte{}, 0o644); err != nil {
		return fmt.Errorf("cannot create README.md: %v", err)
	}
	return nil
}

func startTemplateWindows(tmux tmuxx.Client, session, projectName, projectPath string, commands map[string][]string) ([]string, error) {
	windows, err := tmux.ListWindows(session)
	if err != nil {
		return nil, err
	}
	available := make(map[string]bool, len(windows))
	for _, window := range windows {
		available[window] = true
	}
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)
	started := make([]string, 0, len(names))
	for _, window := range names {
		if !available[window] {
			fmt.Fprintf(os.Stderr, "template window %q is not present in session %s; skipping\n", window, session)
			continue
		}
		target := session + ":" + window
		paneCommand, err := tmux.PaneCurrentCommand(target)
		if err != nil {
			return nil, err
		}
		if !tmuxx.IsShell(paneCommand) {
			fmt.Fprintf(os.Stderr, "template window %s is busy (pane command %q); skipping\n", target, paneCommand)
			continue
		}
		argv := substituteProjectArgs(commands[window], projectName, projectPath)
		quoted := make([]string, len(argv))
		for i, token := range argv {
			quoted[i] = tmuxx.ShellSingleQuote(token)
		}
		if err := tmux.SendKeysLiteral(target, strings.Join(quoted, " ")); err != nil {
			return nil, err
		}
		if err := tmux.SendEnter(target); err != nil {
			return nil, err
		}
		fmt.Fprintf(os.Stderr, "started template command in %s\n", target)
		started = append(started, window)
	}
	return started, nil
}

func substituteProjectArgs(argv []string, name, path string) []string {
	result := make([]string, len(argv))
	for i, token := range argv {
		token = strings.ReplaceAll(token, "{name}", name)
		result[i] = strings.ReplaceAll(token, "{path}", path)
	}
	return result
}
