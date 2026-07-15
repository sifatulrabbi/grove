package fleet

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/testutil"
)

func testFleetConfig(personalRoot, workRoot string) config.Config {
	cfg := config.Defaults()
	personal := cfg.Profiles["personal"]
	personal.Name, personal.Root, personal.SessionPrefix = "personal", personalRoot, "p-"
	work := cfg.Profiles["work"]
	work.Name, work.Root, work.SessionPrefix = "work", workRoot, "w-"
	cfg.Profiles = map[string]config.Profile{"personal": personal, "work": work}
	cfg.DefaultProfile = "personal"
	return cfg
}

func seedFakeSession(t *testing.T, fake *testutil.FakeTmux, session string, windows ...string) {
	t.Helper()
	f, err := os.OpenFile(fake.StatePath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(session + "\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	wf, err := os.OpenFile(fake.WindowsPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer wf.Close()
	for _, window := range windows {
		if _, err := wf.WriteString(session + "\t" + window + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanIsBoundedCompleteAndBatchesTmux(t *testing.T) {
	testutil.RequireGit(t)
	base := testutil.ItestDir(t)
	personalRoot := filepath.Join(base, "personal")
	workRoot := filepath.Join(base, "work")
	alpha := filepath.Join(personalRoot, "alpha")
	beta := filepath.Join(workRoot, "beta")
	nested := filepath.Join(personalRoot, "group", "nested")
	outside := filepath.Join(base, "outside", "zeta")
	for _, repo := range []string{alpha, beta, nested, outside} {
		testutil.InitGitRepo(t, repo)
	}
	worktree := filepath.Join(alpha, ".worktrees", "alpha-fix-auth")
	testutil.RunGit(t, alpha, "worktree", "add", "-q", "-b", "task/fix-auth", worktree)

	fake := testutil.NewFakeTmux(t)
	seedFakeSession(t, fake, "p-alpha", "shell", "agent-codex", "agent-claude-fable")
	seedFakeSession(t, fake, "p-alpha-fix-auth", "shell", "agent-review")
	fake.SetPaneCommandFor(t, "p-alpha:agent-codex", "node")
	fake.SetPaneCommandFor(t, "p-alpha:agent-claude-fable", "zsh")
	fake.SetPaneCommandFor(t, "p-alpha-fix-auth:agent-review", "python")

	rows, err := Scan(testFleetConfig(personalRoot, workRoot), outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %+v, want 4 (two rooted projects, one worktree, one outside-cwd project)", rows)
	}
	if rows[0].Repo != "zeta" || !rows[0].CurrentRepo {
		t.Errorf("first personal row = %+v, want cwd repo zeta sorted first", rows[0])
	}
	var alphaProject, alphaTask *Row
	for i := range rows {
		if rows[i].Path == nested {
			t.Fatalf("nested depth-2 repo was scanned: %+v", rows[i])
		}
		if rows[i].Path == alpha {
			alphaProject = &rows[i]
		}
		if rows[i].Path == worktree {
			alphaTask = &rows[i]
		}
	}
	if alphaProject == nil || alphaTask == nil {
		t.Fatalf("rows missing alpha project or worktree: %+v", rows)
	}
	if alphaProject.Session == nil || *alphaProject.Session != "p-alpha" {
		t.Errorf("alpha session = %v", alphaProject.Session)
	}
	wantAgents := []Agent{{Name: "claude-fable", Running: false}, {Name: "codex", Running: true}}
	if !reflect.DeepEqual(alphaProject.Agents, wantAgents) {
		t.Errorf("alpha agents = %+v, want %+v", alphaProject.Agents, wantAgents)
	}
	if alphaTask.Session == nil || !reflect.DeepEqual(alphaTask.Agents, []Agent{{Name: "review", Running: true}}) {
		t.Errorf("alpha task state = %+v", alphaTask)
	}

	listSessions := 0
	for _, line := range fake.Lines(t) {
		if strings.HasPrefix(line, "list-sessions ") {
			listSessions++
		}
		if strings.HasPrefix(line, "has-session ") {
			t.Errorf("scan used per-row has-session: %q", line)
		}
		if strings.HasPrefix(line, "list-windows ") && !strings.Contains(line, "-t =") {
			t.Errorf("list-windows target is not exact: %q", line)
		}
	}
	if listSessions != 1 {
		t.Errorf("list-sessions calls = %d, want exactly 1; log=%v", listSessions, fake.Lines(t))
	}
}

func TestScanWithNoTmuxStillListsEveryProject(t *testing.T) {
	testutil.RequireGit(t)
	root := t.TempDir()
	repo := filepath.Join(root, "quiet")
	testutil.InitGitRepo(t, repo)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	rows, err := Scan(testFleetConfig(root, filepath.Join(t.TempDir(), "missing")), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Repo != "quiet" || rows[0].Session != nil || rows[0].Agents == nil {
		t.Fatalf("rows = %+v, want inactive quiet project with [] agents", rows)
	}
}

func TestScanIncludesNestedCurrentRepository(t *testing.T) {
	testutil.RequireGit(t)
	root := t.TempDir()
	direct := filepath.Join(root, "direct")
	nested := filepath.Join(root, "team", "api")
	testutil.InitGitRepo(t, direct)
	testutil.InitGitRepo(t, nested)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())

	rows, err := Scan(testFleetConfig(root, filepath.Join(t.TempDir(), "missing")), nested)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Path != nested || rows[1].Path != direct {
		t.Fatalf("rows = %+v, want nested current repository plus direct child", rows)
	}
}

func TestScanCurrentScopesMainSubdirectoryAndManagedWorktree(t *testing.T) {
	testutil.RequireGit(t)
	base := testutil.ItestDir(t)
	root := filepath.Join(base, "projects")
	repo := filepath.Join(root, "api")
	other := filepath.Join(root, "web")
	testutil.InitGitRepo(t, repo)
	testutil.InitGitRepo(t, other)
	worktree := filepath.Join(repo, ".worktrees", "api-fix-auth")
	testutil.RunGit(t, repo, "worktree", "add", "-q", "-b", "task/fix-auth", worktree)
	mainSubdir := filepath.Join(repo, "internal", "service")
	worktreeSubdir := filepath.Join(worktree, "internal", "service")
	for _, dir := range []string{mainSubdir, worktreeSubdir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	cfg := testFleetConfig(root, filepath.Join(base, "work"))

	for _, cwd := range []string{repo, mainSubdir, worktree, worktreeSubdir} {
		rows, err := ScanWithOptions(cfg, cwd, ScanOptions{CurrentOnly: true})
		if err != nil {
			t.Fatalf("cwd %s: %v", cwd, err)
		}
		if len(rows) != 2 || rows[0].Path != repo || rows[1].Path != worktree {
			t.Errorf("cwd %s: rows = %+v, want api project and managed worktree only", cwd, rows)
		}
	}
}

func TestScanCurrentOutsideGitReturnsClearError(t *testing.T) {
	testutil.RequireGit(t)
	t.Setenv("PATH", testutil.PathWithoutRealTmux())
	_, err := ScanWithOptions(testFleetConfig(t.TempDir(), t.TempDir()), t.TempDir(), ScanOptions{CurrentOnly: true})
	if err == nil || !strings.Contains(err.Error(), "requires being inside a Git repository") {
		t.Fatalf("error = %v, want clear outside-Git error", err)
	}
}

func TestResolveTargetCurrentTaskThenQualifiedProject(t *testing.T) {
	testutil.RequireGit(t)
	base := t.TempDir()
	currentRepo := filepath.Join(base, "current")
	testutil.InitGitRepo(t, currentRepo)
	cfg := testFleetConfig(filepath.Join(base, "personal"), filepath.Join(base, "work"))
	title := "fix-auth"
	rows := []Row{
		{Profile: "personal", Repo: "current", Title: &title, Path: filepath.Join(currentRepo, ".worktrees", "current-fix-auth"), ExpectedSession: "p-current-fix-auth", CurrentRepo: true},
		{Profile: "work", Repo: "fix-auth", Path: filepath.Join(base, "work", "fix-auth"), ExpectedSession: "w-fix-auth"},
	}
	target, err := ResolveTarget(cfg, rows, "fix-auth", "work", currentRepo)
	if err != nil {
		t.Fatal(err)
	}
	if target.Title == nil || *target.Title != "fix-auth" || target.Repo != "current" {
		t.Errorf("target = %+v, want current-repo task to shadow project", target)
	}
}

func TestResolveTargetAmbiguityAndProfileQualifier(t *testing.T) {
	cfg := testFleetConfig("/personal", "/work")
	rows := []Row{
		{Profile: "personal", Repo: "api", Path: "/personal/api", ExpectedSession: "p-api"},
		{Profile: "work", Repo: "api", Path: "/work/api", ExpectedSession: "w-api"},
	}
	if _, err := ResolveTarget(cfg, rows, "api", "", t.TempDir()); err == nil || !strings.Contains(err.Error(), "grove open api at personal") || !strings.Contains(err.Error(), "grove open api at work") {
		t.Fatalf("ambiguous error = %v", err)
	}
	target, err := ResolveTarget(cfg, rows, "api", "work", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if target.Profile.Name != "work" || target.Session != "w-api" {
		t.Errorf("qualified target = %+v", target)
	}
	if _, err := ResolveTarget(cfg, rows, "missing", "bogus", t.TempDir()); err == nil || !strings.Contains(err.Error(), "known profiles") {
		t.Errorf("unknown profile error = %v", err)
	}
}
