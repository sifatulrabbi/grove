package doctor

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/skills"
)

func TestRunHealthySetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, path := range []string{
		filepath.Join(home, "projects"),
		filepath.Join(home, "work", "sequesto", "repos"),
		filepath.Join(home, ".claude", "skills", "grove"),
		filepath.Join(home, ".agents", "skills", "grove"),
	} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		filepath.Join(home, ".claude", "skills", "grove", "SKILL.md"),
		filepath.Join(home, ".agents", "skills", "grove", "SKILL.md"),
	} {
		if err := os.WriteFile(path, skills.GroveSkillMD, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	bin := t.TempDir()
	installTool(t, bin, "git", `
if [ "${1:-}" = "rev-parse" ]; then
  printf 'fatal: not a git repository\n' >&2
  exit 1
fi
`)
	for _, name := range []string{"tmux", "gh", "go", "bun", "uv"} {
		installTool(t, bin, name, "")
	}
	t.Setenv("PATH", bin)

	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte(`default_profile = "personal"`), 0o644); err != nil {
		t.Fatal(err)
	}
	report := Run(Options{ConfigPath: configPath, HomeDir: home, WorkingDir: t.TempDir()})

	if report.Summary.Warnings != 0 || report.Summary.Failures != 0 {
		t.Fatalf("Run() summary = %#v, want no warnings/failures; checks=%#v", report.Summary, report.Checks)
	}
	for _, name := range []string{"git", "tmux", "gh", "config", "config keys", "legacy config", "profile personal", "profile work", "template go", "template py", "template ts", "Claude skill", "agent skill", "current repository"} {
		if got := findCheck(t, report, name); got.Status != Pass {
			t.Errorf("check %q status = %q, want pass (%s)", name, got.Status, got.Detail)
		}
	}
}

func TestRunReportsConfigAndSetupWarnings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := t.TempDir()
	installTool(t, bin, "git", `
if [ "${1:-}" = "rev-parse" ]; then
  printf 'fatal: not a git repository\n' >&2
  exit 1
fi
`)
	t.Setenv("PATH", bin)

	configPath := filepath.Join(t.TempDir(), "config.toml")
	content := `
projects_dir = "/definitely/missing/legacy-projects"
mystery_key = true

[profiles.personal]
root = "/definitely/missing/personal"

[templates.custom]
steps = [{ argv = ["missing-custom-tool"] }]
`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	report := Run(Options{ConfigPath: configPath, HomeDir: home, WorkingDir: t.TempDir()})

	if report.Summary.Failures != 0 {
		t.Fatalf("Run() failures = %d, want 0; checks=%#v", report.Summary.Failures, report.Checks)
	}
	assertWarnContains(t, report, "tmux", "not found")
	assertWarnContains(t, report, "gh", "not found")
	assertWarnContains(t, report, "config keys", "mystery_key")
	assertWarnContains(t, report, "legacy config", "projects_dir")
	assertWarnContains(t, report, "profile personal", "does not exist")
	assertWarnContains(t, report, "template custom", "missing-custom-tool")
	assertWarnContains(t, report, "Claude skill", "not installed")
	assertWarnContains(t, report, "agent skill", "not installed")
}

func TestRunInvalidConfigIsHardFailure(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"git", "tmux", "gh"} {
		installTool(t, bin, name, "")
	}
	t.Setenv("PATH", bin)
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte("[not valid"), 0o644); err != nil {
		t.Fatal(err)
	}

	report := Run(Options{ConfigPath: configPath, HomeDir: t.TempDir(), WorkingDir: t.TempDir()})
	check := findCheck(t, report, "config")
	if check.Status != Fail || !strings.Contains(check.Detail, "invalid config") {
		t.Errorf("config check = %#v, want invalid-config failure", check)
	}
	if !report.HasFailures() {
		t.Error("HasFailures() = false, want true")
	}
}

func TestRunFindsStaleWorktreeAndOrphanSessionReadOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repoRoot := filepath.Join(t.TempDir(), "repo")
	live := filepath.Join(repoRoot, ".worktrees", "repo-live")
	stale := filepath.Join(repoRoot, ".worktrees", "repo-stale")
	if err := os.MkdirAll(live, 0o755); err != nil {
		t.Fatal(err)
	}
	workRoot := filepath.Join(home, "work", "sequesto", "repos")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	gitLog := filepath.Join(t.TempDir(), "git.log")
	tmuxLog := filepath.Join(t.TempDir(), "tmux.log")
	t.Setenv("DOCTOR_REPO_ROOT", repoRoot)
	t.Setenv("DOCTOR_LIVE_WORKTREE", live)
	t.Setenv("DOCTOR_STALE_WORKTREE", stale)
	t.Setenv("DOCTOR_GIT_LOG", gitLog)
	t.Setenv("DOCTOR_TMUX_LOG", tmuxLog)
	installTool(t, bin, "git", `
printf '%s\n' "$*" >> "$DOCTOR_GIT_LOG"
if [ "$1" = "rev-parse" ]; then
  printf '%s\n' "$DOCTOR_REPO_ROOT"
elif [ "$1" = "worktree" ] && [ "$2" = "list" ]; then
  printf 'worktree %s\nHEAD abc\nbranch refs/heads/main\n\n' "$DOCTOR_REPO_ROOT"
  printf 'worktree %s\nHEAD def\nbranch refs/heads/topic/live\n\n' "$DOCTOR_LIVE_WORKTREE"
  printf 'worktree %s\nHEAD ghi\nbranch refs/heads/topic/stale\n\n' "$DOCTOR_STALE_WORKTREE"
else
  exit 97
fi
`)
	installTool(t, bin, "tmux", `
printf '%s\n' "$*" >> "$DOCTOR_TMUX_LOG"
if [ "$1" != "list-sessions" ]; then
  exit 96
fi
printf '%s\n' 'proj-repo' 'proj-repo-live' 'proj-repo-stale' 'proj-repo-orphan' 'unrelated'
`)
	for _, name := range []string{"gh", "go", "bun", "uv"} {
		installTool(t, bin, name, "")
	}
	t.Setenv("PATH", bin)

	configPath := filepath.Join(t.TempDir(), "config.toml")
	configText := "[profiles.personal]\nroot = " + quoteTOML(filepath.Dir(repoRoot)) + "\n" +
		"[profiles.work]\nroot = " + quoteTOML(workRoot) + "\n"
	if err := os.WriteFile(configPath, []byte(configText), 0o644); err != nil {
		t.Fatal(err)
	}
	report := Run(Options{ConfigPath: configPath, HomeDir: home, WorkingDir: repoRoot})

	assertWarnContains(t, report, "registered worktrees", stale)
	assertWarnContains(t, report, "repository sessions", "proj-repo-orphan")
	if got := findCheck(t, report, "repository sessions").Detail; strings.Contains(got, "unrelated") {
		t.Errorf("repository sessions detail = %q, should ignore unrelated sessions", got)
	}
	if got := readLines(t, tmuxLog); !reflect.DeepEqual(got, []string{"list-sessions -F #{session_name}"}) {
		t.Errorf("tmux calls = %#v, want one read-only list-sessions call", got)
	}
	if got := readLines(t, gitLog); !reflect.DeepEqual(got, []string{"rev-parse --show-toplevel", "worktree list --porcelain"}) {
		t.Errorf("git calls = %#v, want read-only repository probes", got)
	}
}

func findCheck(t *testing.T, report Report, name string) Check {
	t.Helper()
	for _, check := range report.Checks {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("missing check %q in %#v", name, report.Checks)
	return Check{}
}

func assertWarnContains(t *testing.T, report Report, name, substring string) {
	t.Helper()
	check := findCheck(t, report, name)
	if check.Status != Warn || !strings.Contains(check.Detail, substring) {
		t.Errorf("check %q = %#v, want warning containing %q", name, check, substring)
	}
}

func installTool(t *testing.T, dir, name, body string) {
	t.Helper()
	script := "#!/bin/sh\nset -eu\n" + body + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, line := range strings.Split(string(content), "\n") {
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}

func quoteTOML(value string) string {
	return `"` + strings.ReplaceAll(value, `\`, `\\`) + `"`
}
