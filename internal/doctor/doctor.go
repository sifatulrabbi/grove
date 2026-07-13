// Package doctor performs read-only health checks for Grove.
package doctor

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/sifatulrabbi/grove/skills"
)

// Status is the severity of one doctor check.
type Status string

const (
	Pass Status = "pass"
	Warn Status = "warn"
	Fail Status = "fail"
)

// Check is one independently useful health result.
type Check struct {
	Name       string `json:"name"`
	Status     Status `json:"status"`
	Detail     string `json:"detail"`
	Suggestion string `json:"suggestion,omitempty"`
}

// Summary contains stable counts for human and machine consumers.
type Summary struct {
	Passed   int `json:"passed"`
	Warnings int `json:"warnings"`
	Failures int `json:"failures"`
}

// Report is the complete read-only doctor result.
type Report struct {
	Checks  []Check `json:"checks"`
	Summary Summary `json:"summary"`
}

// HasFailures reports whether doctor found a hard failure.
func (r Report) HasFailures() bool { return r.Summary.Failures > 0 }

// Options locates the state doctor may inspect. Empty values use the current
// process defaults.
type Options struct {
	ConfigPath string
	HomeDir    string
	WorkingDir string
}

// Run performs all checks without mutating configuration, repositories,
// sessions, or installed skills.
func Run(opts Options) Report {
	var report Report
	addToolChecks(&report)

	configPath, pathErr := configPath(opts.ConfigPath)
	var cfg config.Config
	configOK := false
	if pathErr != nil {
		report.add(Check{Name: "config", Status: Fail, Detail: pathErr.Error()})
	} else {
		loaded, err := config.LoadFrom(configPath)
		if err != nil {
			report.add(Check{Name: "config", Status: Fail, Detail: err.Error(), Suggestion: "fix the config file and run grove doctor again"})
		} else {
			cfg, configOK = loaded, true
			if _, err := os.Stat(configPath); errors.Is(err, os.ErrNotExist) {
				report.add(Check{Name: "config", Status: Pass, Detail: "valid; using built-in defaults"})
			} else {
				report.add(Check{Name: "config", Status: Pass, Detail: "valid: " + configPath})
			}
			addConfigChecks(&report, configPath, cfg)
		}
	}

	home, homeErr := homeDir(opts.HomeDir)
	if homeErr != nil {
		report.add(Check{Name: "bundled skills", Status: Warn, Detail: homeErr.Error(), Suggestion: "set HOME so skill installations can be checked"})
	} else {
		addSkillChecks(&report, home)
	}

	if configOK {
		workingDir, err := workingDir(opts.WorkingDir)
		if err != nil {
			report.add(Check{Name: "current repository", Status: Warn, Detail: err.Error()})
		} else {
			addRepositoryChecks(&report, cfg, workingDir)
		}
	}

	return report
}

func (r *Report) add(check Check) {
	r.Checks = append(r.Checks, check)
	switch check.Status {
	case Pass:
		r.Summary.Passed++
	case Warn:
		r.Summary.Warnings++
	case Fail:
		r.Summary.Failures++
	}
}

func addToolChecks(report *Report) {
	tools := []struct {
		name    string
		missing Status
		hint    string
	}{
		{name: "git", missing: Fail, hint: "install git; Grove cannot manage repositories without it"},
		{name: "tmux", missing: Warn, hint: "install tmux to use Grove sessions"},
		{name: "gh", missing: Warn, hint: "install GitHub CLI to use grove publish"},
	}
	for _, tool := range tools {
		path, err := exec.LookPath(tool.name)
		if err != nil {
			report.add(Check{Name: tool.name, Status: tool.missing, Detail: "not found on PATH", Suggestion: tool.hint})
			continue
		}
		report.add(Check{Name: tool.name, Status: Pass, Detail: "found: " + path})
	}
}

func addConfigChecks(report *Report, path string, cfg config.Config) {
	if len(cfg.UndecodedKeys) == 0 {
		report.add(Check{Name: "config keys", Status: Pass, Detail: "all keys are recognized"})
	} else {
		report.add(Check{
			Name:       "config keys",
			Status:     Warn,
			Detail:     "unrecognized keys: " + strings.Join(cfg.UndecodedKeys, ", "),
			Suggestion: "check these keys for typos",
		})
	}

	legacy, err := legacyKeys(path)
	if err != nil {
		report.add(Check{Name: "legacy config", Status: Warn, Detail: err.Error()})
	} else if len(legacy) == 0 {
		report.add(Check{Name: "legacy config", Status: Pass, Detail: "no legacy flat keys found"})
	} else {
		report.add(Check{
			Name:       "legacy config",
			Status:     Warn,
			Detail:     "legacy flat keys present: " + strings.Join(legacy, ", "),
			Suggestion: "move workspace settings into defaults/profiles; Claude keys remain compatibility-only",
		})
	}

	profileNames := make([]string, 0, len(cfg.Profiles))
	for name := range cfg.Profiles {
		profileNames = append(profileNames, name)
	}
	sort.Strings(profileNames)
	for _, name := range profileNames {
		root := cfg.Profiles[name].Root
		info, err := os.Stat(root)
		switch {
		case err == nil && info.IsDir():
			report.add(Check{Name: "profile " + name, Status: Pass, Detail: "root exists: " + root})
		case err == nil:
			report.add(Check{Name: "profile " + name, Status: Warn, Detail: "root is not a directory: " + root, Suggestion: "choose or create a profile directory"})
		case errors.Is(err, os.ErrNotExist):
			report.add(Check{Name: "profile " + name, Status: Warn, Detail: "root does not exist: " + root, Suggestion: "create it before using this profile"})
		default:
			report.add(Check{Name: "profile " + name, Status: Warn, Detail: fmt.Sprintf("cannot inspect root %s: %v", root, err)})
		}
	}

	addTemplateChecks(report, cfg)
}

func addTemplateChecks(report *Report, cfg config.Config) {
	templateNames := make([]string, 0, len(cfg.Templates))
	for name := range cfg.Templates {
		templateNames = append(templateNames, name)
	}
	sort.Strings(templateNames)
	for _, name := range templateNames {
		template := cfg.Templates[name]
		executables := make(map[string]struct{})
		for _, step := range template.Steps {
			if len(step.Argv) > 0 {
				executables[step.Argv[0]] = struct{}{}
			}
		}
		for _, argv := range template.Windows {
			if len(argv) > 0 {
				executables[argv[0]] = struct{}{}
			}
		}
		names := make([]string, 0, len(executables))
		for executable := range executables {
			names = append(names, executable)
		}
		sort.Strings(names)
		for _, executable := range names {
			if path, err := exec.LookPath(executable); err == nil {
				report.add(Check{Name: "template " + name, Status: Pass, Detail: fmt.Sprintf("executable %q found: %s", executable, path)})
			} else {
				report.add(Check{Name: "template " + name, Status: Warn, Detail: fmt.Sprintf("executable %q not found on PATH", executable), Suggestion: "install it before using this template"})
			}
		}
	}
}

func addSkillChecks(report *Report, home string) {
	targets := []struct {
		name string
		path string
	}{
		{name: "Claude skill", path: filepath.Join(home, ".claude", "skills", "grove", "SKILL.md")},
		{name: "agent skill", path: filepath.Join(home, ".agents", "skills", "grove", "SKILL.md")},
	}
	for _, target := range targets {
		content, err := os.ReadFile(target.path)
		switch {
		case err == nil && bytes.Equal(content, skills.GroveSkillMD):
			report.add(Check{Name: target.name, Status: Pass, Detail: "current: " + target.path})
		case err == nil:
			report.add(Check{Name: target.name, Status: Warn, Detail: "outdated: " + target.path, Suggestion: "run grove skill install"})
		case errors.Is(err, os.ErrNotExist):
			report.add(Check{Name: target.name, Status: Warn, Detail: "not installed: " + target.path, Suggestion: "run grove skill install"})
		default:
			report.add(Check{Name: target.name, Status: Warn, Detail: fmt.Sprintf("cannot read %s: %v", target.path, err)})
		}
	}
}

func addRepositoryChecks(report *Report, cfg config.Config, cwd string) {
	root, err := repoRoot(cwd)
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			report.add(Check{Name: "current repository", Status: Pass, Detail: "not inside a git repository; repository checks skipped"})
			return
		}
		report.add(Check{Name: "current repository", Status: Warn, Detail: "cannot inspect repository: " + err.Error()})
		return
	}

	worktrees, err := gitx.ListManagedWorktrees(root)
	if err != nil {
		report.add(Check{Name: "registered worktrees", Status: Warn, Detail: err.Error()})
		return
	}
	var stale []string
	for _, worktree := range worktrees {
		if _, err := os.Stat(worktree.Path); errors.Is(err, os.ErrNotExist) {
			stale = append(stale, worktree.Path)
		}
	}
	if len(stale) == 0 {
		report.add(Check{Name: "registered worktrees", Status: Pass, Detail: "no stale Grove worktrees"})
	} else {
		sort.Strings(stale)
		report.add(Check{Name: "registered worktrees", Status: Warn, Detail: "registered paths are missing: " + strings.Join(stale, ", "), Suggestion: "review them with git worktree list before pruning manually"})
	}

	if _, err := exec.LookPath("tmux"); err != nil {
		report.add(Check{Name: "repository sessions", Status: Pass, Detail: "tmux unavailable; orphan-session check skipped"})
		return
	}
	sessions, err := tmuxSessions()
	if err != nil {
		report.add(Check{Name: "repository sessions", Status: Warn, Detail: "cannot list tmux sessions: " + err.Error()})
		return
	}
	profile := cfg.Resolve(root)
	repoName := filepath.Base(root)
	projectSession := tmuxx.NormalizeSessionName(profile.SessionPrefix + repoName)
	expected := map[string]struct{}{projectSession: {}}
	for _, worktree := range worktrees {
		expected[tmuxx.NormalizeSessionName(projectSession+"-"+worktree.Title)] = struct{}{}
	}
	var orphaned []string
	for _, session := range sessions {
		if session != projectSession && !strings.HasPrefix(session, projectSession+"-") {
			continue
		}
		if _, ok := expected[session]; !ok {
			orphaned = append(orphaned, session)
		}
	}
	if len(orphaned) == 0 {
		report.add(Check{Name: "repository sessions", Status: Pass, Detail: "no orphan Grove sessions"})
	} else {
		sort.Strings(orphaned)
		report.add(Check{Name: "repository sessions", Status: Warn, Detail: "sessions have no matching project/worktree: " + strings.Join(orphaned, ", "), Suggestion: "inspect each exact session before removing it manually"})
	}
}

func repoRoot(cwd string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = cwd
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(errOut.String())
		if message == "" {
			message = err.Error()
		}
		return "", errors.New(message)
	}
	return strings.TrimSpace(out.String()), nil
}

func tmuxSessions() ([]string, error) {
	cmd := exec.Command("tmux", "list-sessions", "-F", "#{session_name}")
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(errOut.String())
		if strings.Contains(message, "no server running") || strings.Contains(message, "failed to connect") {
			return nil, nil
		}
		if message == "" {
			message = err.Error()
		}
		return nil, errors.New(message)
	}
	return nonEmptyLines(out.String()), nil
}

func nonEmptyLines(value string) []string {
	var lines []string
	for _, line := range strings.Split(value, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func legacyKeys(path string) ([]string, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var raw map[string]any
	metadata, err := toml.DecodeFile(path, &raw)
	if err != nil {
		return nil, err
	}
	candidates := []string{
		"projects_dir", "work_dir", "default_company", "branch_prefix", "copy_patterns",
		"create_dirs", "session_prefix", "tmux_windows", "claude_command", "claude_fallback",
		"claude_window", "kickoff_message", "trust_prompt_wait",
	}
	var found []string
	for _, key := range candidates {
		if metadata.IsDefined(key) {
			found = append(found, key)
		}
	}
	return found, nil
}

func configPath(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	return config.DefaultPath()
}

func homeDir(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	return os.UserHomeDir()
}

func workingDir(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	return os.Getwd()
}
