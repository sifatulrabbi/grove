// Package fleet discovers Grove projects and managed worktrees without a
// daemon or state file. Its scan is deliberately bounded to direct children
// of configured profile roots.
package fleet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
)

// Agent is the state of one agent-* tmux window.
type Agent struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
}

// Row is one project or managed worktree in the cross-repository inventory.
// Title and Branch are nil for project rows.
type Row struct {
	Profile       string  `json:"profile"`
	Repo          string  `json:"repo"`
	Title         *string `json:"title"`
	Branch        *string `json:"branch"`
	Path          string  `json:"path"`
	Session       *string `json:"session"`
	SessionActive bool    `json:"session_active"`
	Agents        []Agent `json:"agents"`

	ExpectedSession string `json:"-"`
	CurrentRepo     bool   `json:"-"`
}

// Target is a resolved project or worktree suitable for open/launch.
type Target struct {
	Profile config.Profile
	Repo    string
	Title   *string
	Path    string
	Session string
}

// ScanOptions controls inventory discovery. The default preserves the global
// scan used by commands that resolve targets across repositories.
type ScanOptions struct {
	CurrentOnly bool
	Tmux        TmuxClient
}

// TmuxClient is the read-only tmux capability required by fleet discovery.
type TmuxClient interface {
	Available() bool
	ListSessions() ([]string, error)
	ListWindows(string) ([]string, error)
	PaneCurrentCommand(string) (string, error)
}

func resolveTmux(client TmuxClient) TmuxClient {
	if client == nil {
		return tmuxx.DefaultClient()
	}
	return client
}

// Scan builds a complete project/worktree inventory from configured roots.
func Scan(cfg config.Config, cwd string) ([]Row, error) {
	return ScanWithOptions(cfg, cwd, ScanOptions{})
}

// ScanWithOptions builds a project/worktree inventory with explicit discovery
// options.
func ScanWithOptions(cfg config.Config, cwd string, options ScanOptions) ([]Row, error) {
	tmux := resolveTmux(options.Tmux)
	currentRoot := ""
	if root, err := gitx.MainRepoRootAt(cwd); err == nil {
		currentRoot = filepath.Clean(root)
	} else if options.CurrentOnly {
		return nil, fmt.Errorf("current scan requires being inside a Git repository: %v", err)
	}

	type discoveredRepo struct {
		path    string
		profile string
	}
	reposByPath := make(map[string]discoveredRepo)
	if options.CurrentOnly {
		profile := cfg.Resolve(currentRoot)
		reposByPath[currentRoot] = discoveredRepo{path: currentRoot, profile: profile.Name}
	} else {
		profileNames := make([]string, 0, len(cfg.Profiles))
		for name := range cfg.Profiles {
			profileNames = append(profileNames, name)
		}
		sort.Strings(profileNames)
		for _, profileName := range profileNames {
			profile := cfg.Profiles[profileName]
			entries, err := os.ReadDir(profile.Root)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("scan profile %s at %s: %v", profileName, profile.Root, err)
			}
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				path := filepath.Join(profile.Root, entry.Name())
				if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
					continue
				}
				clean := filepath.Clean(path)
				if _, exists := reposByPath[clean]; !exists {
					reposByPath[clean] = discoveredRepo{path: clean, profile: profileName}
				}
			}
		}

		if currentRoot != "" {
			profile := cfg.Resolve(currentRoot)
			reposByPath[currentRoot] = discoveredRepo{path: currentRoot, profile: profile.Name}
		}
	}

	repos := make([]discoveredRepo, 0, len(reposByPath))
	for _, repo := range reposByPath {
		repos = append(repos, repo)
	}
	rows := make([]Row, 0, len(repos))
	for _, repo := range repos {
		profile, ok := cfg.Profiles[repo.profile]
		if !ok {
			continue
		}
		repoName := filepath.Base(repo.path)
		rows = append(rows, Row{
			Profile: repo.profile, Repo: repoName, Path: repo.path,
			Agents: []Agent{}, ExpectedSession: tmuxx.NormalizeSessionName(profile.SessionPrefix + repoName),
			CurrentRepo: repo.path == currentRoot,
		})
		if info, err := os.Stat(filepath.Join(repo.path, ".worktrees")); err == nil && info.IsDir() {
			worktrees, err := gitx.ListManagedWorktrees(repo.path)
			if err != nil {
				return nil, fmt.Errorf("list worktrees for %s: %v", repo.path, err)
			}
			for _, wt := range worktrees {
				title, branch := wt.Title, wt.Branch
				rows = append(rows, Row{
					Profile: repo.profile, Repo: repoName, Title: &title, Branch: &branch, Path: wt.Path,
					Agents: []Agent{}, ExpectedSession: tmuxx.NormalizeSessionName(profile.SessionPrefix + repoName + "-" + wt.Title),
					CurrentRepo: repo.path == currentRoot,
				})
			}
		}
	}

	if tmux.Available() {
		sessions, err := tmux.ListSessions()
		if err != nil {
			return nil, fmt.Errorf("list tmux sessions: %v", err)
		}
		live := make(map[string]struct{}, len(sessions))
		for _, session := range sessions {
			live[session] = struct{}{}
		}
		agentsBySession := make(map[string][]Agent)
		for i := range rows {
			if _, ok := live[rows[i].ExpectedSession]; !ok {
				continue
			}
			session := rows[i].ExpectedSession
			rows[i].Session = &session
			rows[i].SessionActive = true
			agents, ok := agentsBySession[session]
			if !ok {
				agents, err = inspectAgents(tmux, session)
				if err != nil {
					return nil, err
				}
				agentsBySession[session] = agents
			}
			rows[i].Agents = append([]Agent{}, agents...)
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Profile != rows[j].Profile {
			return rows[i].Profile < rows[j].Profile
		}
		if rows[i].Repo != rows[j].Repo {
			if rows[i].CurrentRepo != rows[j].CurrentRepo {
				return rows[i].CurrentRepo
			}
			return rows[i].Repo < rows[j].Repo
		}
		if rows[i].Title == nil {
			return rows[j].Title != nil
		}
		if rows[j].Title == nil {
			return false
		}
		return *rows[i].Title < *rows[j].Title
	})
	return rows, nil
}

func inspectAgents(tmux TmuxClient, session string) ([]Agent, error) {
	windows, err := tmux.ListWindows(session)
	if err != nil {
		return nil, fmt.Errorf("list windows for tmux session %s: %v", session, err)
	}
	agents := make([]Agent, 0)
	for _, window := range windows {
		name, ok := strings.CutPrefix(window, "agent-")
		if !ok || name == "" {
			continue
		}
		paneCommand, err := tmux.PaneCurrentCommand(session + ":" + window)
		if err != nil {
			return nil, fmt.Errorf("inspect agent window %s:%s: %v", session, window, err)
		}
		agents = append(agents, Agent{Name: name, Running: !tmuxx.IsShell(paneCommand)})
	}
	sort.Slice(agents, func(i, j int) bool { return agents[i].Name < agents[j].Name })
	return agents, nil
}

// ResolveTarget gives a current-repo task precedence, then resolves a project
// name across the inventory. profileName restricts project matching only.
func ResolveTarget(cfg config.Config, rows []Row, name, profileName, cwd string) (Target, error) {
	currentRoot := ""
	if root, err := gitx.MainRepoRootAt(cwd); err == nil {
		currentRoot = filepath.Clean(root)
	}
	for _, row := range rows {
		if row.Title != nil && row.CurrentRepo && *row.Title == name {
			return rowTarget(cfg, row), nil
		}
	}

	matches := make([]Row, 0)
	for _, row := range rows {
		if row.Title == nil && row.Repo == name && (profileName == "" || row.Profile == profileName) {
			matches = append(matches, row)
		}
	}
	if len(matches) == 1 {
		return rowTarget(cfg, matches[0]), nil
	}
	if len(matches) > 1 {
		forms := make([]string, 0, len(matches))
		for _, row := range matches {
			forms = append(forms, fmt.Sprintf("grove open %s at %s", name, row.Profile))
		}
		sort.Strings(forms)
		return Target{}, fmt.Errorf("project %q is ambiguous; choose %s", name, strings.Join(forms, " or "))
	}

	candidates := candidateNames(rows, currentRoot)
	if profileName != "" {
		if _, ok := cfg.Profiles[profileName]; !ok {
			return Target{}, fmt.Errorf("unknown profile %q; known profiles: %s", profileName, strings.Join(sortedProfileNames(cfg), ", "))
		}
	}
	if len(candidates) == 0 {
		return Target{}, fmt.Errorf("unknown target %q; no projects or current-repo tasks were found", name)
	}
	return Target{}, fmt.Errorf("unknown target %q; known targets: %s", name, strings.Join(candidates, ", "))
}

func rowTarget(cfg config.Config, row Row) Target {
	return Target{Profile: cfg.Profiles[row.Profile], Repo: row.Repo, Title: row.Title, Path: row.Path, Session: row.ExpectedSession}
}

func candidateNames(rows []Row, currentRoot string) []string {
	seen := make(map[string]struct{})
	for _, row := range rows {
		if row.Title == nil {
			seen[row.Repo] = struct{}{}
		} else if row.CurrentRepo || currentRoot == "" {
			seen[*row.Title] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for name := range seen {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func sortedProfileNames(cfg config.Config) []string {
	names := make([]string, 0, len(cfg.Profiles))
	for name := range cfg.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
