package testutil

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// RealSandbox is an isolated environment for integration tests that must use
// the real Git and tmux binaries. It does not replace either dependency with a
// test double. Git operates on repositories below the sandbox root, and tmux
// is routed to the dedicated socket server.
type RealSandbox struct {
	root       string
	home       string
	configHome string
	projects   string
	socketPath string
	tmp        string
	tmuxDir    string
	gitBinary  string
	tmuxBinary string
	ghBinary   string
	cleanup    sync.Once
	cleanupErr error
}

// NewRealSandbox creates a filesystem-isolated real-system test environment.
// The root comes from t.TempDir, which is outside the Grove checkout and is
// removed automatically when the test finishes.
func NewRealSandbox(t *testing.T) *RealSandbox {
	t.Helper()
	root := t.TempDir()
	tmuxRoot := "/private/tmp"
	if info, err := os.Stat(tmuxRoot); err != nil || !info.IsDir() {
		tmuxRoot = os.TempDir()
	}
	tmuxDir, err := os.MkdirTemp(tmuxRoot, "grove-tmux-")
	if err != nil {
		t.Fatalf("real sandbox: create tmux directory: %v", err)
	}
	// Register this before any subsequent setup can skip or fail. Cleanup is
	// scoped to the exact temporary socket and never touches the default server.
	s := &RealSandbox{
		root:       root,
		home:       filepath.Join(root, "home"),
		configHome: filepath.Join(root, "config"),
		projects:   filepath.Join(root, "projects"),
		socketPath: filepath.Join(tmuxDir, "s"),
		tmp:        filepath.Join(root, "tmp"),
		tmuxDir:    tmuxDir,
	}
	// Register cleanup before any later setup can skip or fail.
	t.Cleanup(func() {
		s.Cleanup()
		if err := s.CleanupError(); err != nil {
			t.Errorf("real sandbox cleanup: %v; preserve %s for manual recovery", err, s.tmuxDir)
		}
	})
	ownerMarker := filepath.Join(tmuxDir, "grove-real-sandbox.owner")
	if err := os.WriteFile(ownerMarker, []byte(s.socketPath+"\n"), 0o600); err != nil {
		t.Fatalf("real sandbox: write tmux ownership marker: %v", err)
	}
	tmuxBinary, _ := trustedBinary("tmux")
	ghBinary, _ := trustedBinary("gh")
	s.tmuxBinary = tmuxBinary
	s.ghBinary = ghBinary
	gitBinary, err := trustedBinary("git")
	if err != nil {
		t.Skip("real sandbox requires a system git binary")
	}
	s.gitBinary = gitBinary
	for _, dir := range []string{s.home, s.configHome, s.projects, s.tmp} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("real sandbox: mkdir %s: %v", dir, err)
		}
	}
	return s
}

func (s *RealSandbox) Root() string       { return s.root }
func (s *RealSandbox) Home() string       { return s.home }
func (s *RealSandbox) ConfigHome() string { return s.configHome }
func (s *RealSandbox) Projects() string   { return s.projects }
func (s *RealSandbox) SocketPath() string { return s.socketPath }
func (s *RealSandbox) GitBinary() string  { return s.gitBinary }
func (s *RealSandbox) TmuxBinary() string { return s.tmuxBinary }
func (s *RealSandbox) GhBinary() string   { return s.ghBinary }

// Cleanup terminates only this sandbox's tmux server and temporary socket.
// It is idempotent so a signal coordinator can call it before t.Cleanup.
func (s *RealSandbox) Cleanup() {
	s.cleanup.Do(func() {
		if s.tmuxBinary != "" {
			cmd := exec.Command(s.tmuxBinary, "-S", s.socketPath, "kill-server")
			output, err := cmd.CombinedOutput()
			if err != nil && !strings.Contains(string(output), "no server running") && !strings.Contains(string(output), "failed to connect") {
				s.cleanupErr = fmt.Errorf("kill isolated tmux server: %w: %s", err, strings.TrimSpace(string(output)))
				return
			}
		}
		if err := os.RemoveAll(s.tmuxDir); err != nil {
			s.cleanupErr = fmt.Errorf("remove tmux sandbox directory: %w", err)
		}
	})
}

func (s *RealSandbox) CleanupError() error { return s.cleanupErr }

// InstallInterruptCleanup installs one best-effort SIGINT/SIGTERM handler for
// an opt-in real-system test. The handler is stopped and joined on ordinary
// test cleanup, so it cannot leave goroutines or compete with another handler.
func InstallInterruptCleanup(t *testing.T, cleanup func()) {
	t.Helper()
	signals := make(chan os.Signal, 1)
	done := make(chan struct{})
	finished := make(chan struct{})
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		defer close(finished)
		select {
		case <-signals:
			cleanup()
			os.Exit(1)
		case <-done:
		}
	}()
	t.Cleanup(func() {
		signal.Stop(signals)
		close(done)
		<-finished
	})
}

// Env returns a subprocess environment with an allowlist of harmless locale
// and terminal values. All filesystem, Git, shell, GitHub CLI, and tmux state
// is then explicitly rooted in this sandbox. This prevents ambient Git
// redirection variables from sending real Git operations back to the caller's
// checkout.
func (s *RealSandbox) Env() []string {
	return s.sanitizeEnv(os.Environ())
}

// sandboxPath contains only directories holding the real binaries used by
// the suite plus standard system directories. It intentionally excludes the
// caller's arbitrary PATH entries and shell startup configuration.
func (s *RealSandbox) sandboxPath() string {
	seen := map[string]bool{}
	dirs := make([]string, 0, 8)
	for _, path := range []string{s.gitBinary, s.tmuxBinary, s.ghBinary, "/bin/sh", "/bin/zsh"} {
		if path == "" {
			continue
		}
		dir := filepath.Dir(path)
		if !seen[dir] {
			dirs = append(dirs, dir)
			seen[dir] = true
		}
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

// RequireTmux skips a test when the real tmux binary is unavailable.
func (s *RealSandbox) RequireTmux(t *testing.T) {
	t.Helper()
	if s.tmuxBinary == "" {
		t.Skip("real sandbox requires tmux")
	}
}

// WriteConfig writes the Grove config into the sandbox's XDG config tree.
func (s *RealSandbox) WriteConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(s.configHome, "grove", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("real sandbox: mkdir config: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("real sandbox: write config: %v", err)
	}
	return path
}

// Run executes the real binary from the sandbox root.
func (s *RealSandbox) Run(t *testing.T, binary string, args ...string) (stdout, stderr string, runErr error) {
	t.Helper()
	return s.RunIn(t, s.root, binary, args...)
}

// RunIn executes a real binary with an explicitly selected working directory.
func (s *RealSandbox) RunIn(t *testing.T, dir, binary string, args ...string) (stdout, stderr string, runErr error) {
	t.Helper()
	return s.RunInEnv(t, dir, s.Env(), binary, args...)
}

// RunInEnv executes a real binary with an explicit environment based on the
// sandbox environment. It refuses to start a process whose working directory
// is outside the sandbox containment boundary.
func (s *RealSandbox) RunInEnv(t *testing.T, dir string, env []string, binary string, args ...string) (stdout, stderr string, runErr error) {
	t.Helper()
	return s.runInEnv(t, dir, env, false, binary, args...)
}

// RunInGitHubEnv is the explicit credential-bearing variant for the opt-in
// GitHub suite. General sandbox subprocesses never receive GH_TOKEN.
func (s *RealSandbox) RunInGitHubEnv(t *testing.T, dir string, env []string, binary string, args ...string) (stdout, stderr string, runErr error) {
	t.Helper()
	return s.runInEnv(t, dir, env, true, binary, args...)
}

func (s *RealSandbox) runInEnv(t *testing.T, dir string, env []string, credentials bool, binary string, args ...string) (stdout, stderr string, runErr error) {
	t.Helper()
	if err := s.requireInside(dir); err != nil {
		return "", "", err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir = filepath.Clean(dir)
	cmd.Env = s.sanitizeEnvWithCredentials(env, credentials)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	runErr = cmd.Run()
	return out.String(), errb.String(), runErr
}

// Git runs the real Git binary with the sandbox environment.
func (s *RealSandbox) Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	stdout, stderr, err := s.RunIn(t, dir, s.gitBinary, args...)
	if err != nil {
		t.Fatalf("real sandbox: git %v in %s: %v\nstderr=%s", args, dir, err, stderr)
	}
	return stdout
}

// Tmux runs the real tmux binary against the sandbox's dedicated server.
func (s *RealSandbox) Tmux(t *testing.T, args ...string) string {
	t.Helper()
	cmdArgs := append([]string{"-S", s.socketPath}, args...)
	stdout, stderr, err := s.RunIn(t, s.root, s.tmuxBinary, cmdArgs...)
	if err != nil {
		t.Fatalf("real sandbox: tmux %v: %v\nstderr=%s", args, err, stderr)
	}
	return stdout
}

// InitCommittedRepo creates a real Git repository with a local identity and a
// committed README, suitable for real worktree operations.
func (s *RealSandbox) InitCommittedRepo(t *testing.T, dir string) {
	t.Helper()
	if err := s.requireInside(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("real sandbox: mkdir repo: %v", err)
	}
	s.Git(t, dir, "-c", "init.defaultBranch=main", "init", "-q")
	s.Git(t, dir, "config", "user.email", "grove-real-sandbox@example.com")
	s.Git(t, dir, "config", "user.name", "grove real sandbox")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("real sandbox\n"), 0o644); err != nil {
		t.Fatalf("real sandbox: seed README: %v", err)
	}
	s.Git(t, dir, "add", "README.md")
	s.Git(t, dir, "commit", "-q", "-m", "initial sandbox commit")
}

// InitUnbornRepo creates a real Git repository with a local identity and no
// commit. It is used to exercise Grove's real initial-commit publishing path.
func (s *RealSandbox) InitUnbornRepo(t *testing.T, dir string) {
	s.InitUnbornRepoWithMarker(t, dir, "")
}

// InitUnbornRepoWithMarker is the GitHub-test variant whose unique marker can
// prove that the remote repository belongs to this test before cleanup.
func (s *RealSandbox) InitUnbornRepoWithMarker(t *testing.T, dir, marker string) {
	t.Helper()
	if err := s.requireInside(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("real sandbox: mkdir repo: %v", err)
	}
	s.Git(t, dir, "-c", "init.defaultBranch=main", "init", "-q")
	s.Git(t, dir, "config", "user.email", "grove-real-sandbox@example.com")
	s.Git(t, dir, "config", "user.name", "grove real sandbox")
	content := "real GitHub sandbox\n"
	if marker != "" {
		content += "GROVE_REAL_GITHUB_MARKER=" + marker + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("real sandbox: seed README: %v", err)
	}
}

// RequireInside verifies that a path remains within this sandbox.
func (s *RealSandbox) RequireInside(t *testing.T, path string) {
	t.Helper()
	if err := s.requireInside(path); err != nil {
		t.Fatal(err)
	}
}

func (s *RealSandbox) requireInside(path string) error {
	root, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return fmt.Errorf("real sandbox: resolve root: %w", err)
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("real sandbox: resolve path %s: %w", path, err)
	}
	for candidate := target; ; candidate = filepath.Dir(candidate) {
		if _, statErr := os.Lstat(candidate); statErr == nil {
			resolved, evalErr := filepath.EvalSymlinks(candidate)
			if evalErr != nil {
				return fmt.Errorf("real sandbox: resolve path %s: %w", path, evalErr)
			}
			target = resolved
			break
		} else if !os.IsNotExist(statErr) {
			return fmt.Errorf("real sandbox: inspect path %s: %w", path, statErr)
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			break
		}
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("real sandbox: path %s escapes root %s", path, root)
	}
	return nil
}

func trustedBinary(name string) (string, error) {
	for _, dir := range []string{
		"/usr/bin", "/bin", "/usr/sbin", "/sbin",
		"/usr/local/bin", "/usr/local/sbin", "/opt/homebrew/bin", "/opt/homebrew/sbin",
	} {
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			continue
		}
		return resolved, nil
	}
	return "", fmt.Errorf("trusted %s binary not found in system locations", name)
}

func (s *RealSandbox) sanitizeEnv(env []string) []string {
	return s.sanitizeEnvWithCredentials(env, false)
}

func (s *RealSandbox) sanitizeEnvWithCredentials(env []string, credentials bool) []string {
	allowed := map[string]bool{
		"LANG": true, "LC_ALL": true, "TERM": true, "COLORTERM": true,
		"USER": true, "LOGNAME": true, "TZ": true,
	}
	if credentials {
		allowed["GH_TOKEN"] = true
		allowed["GITHUB_TOKEN"] = true
		allowed["GH_HOST"] = true
	}
	base := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, ok := strings.Cut(entry, "=")
		if ok && allowed[name] {
			base = append(base, entry)
		}
	}
	result := overrideEnv(base,
		"HOME="+s.home,
		"XDG_CONFIG_HOME="+s.configHome,
		"GH_CONFIG_DIR="+filepath.Join(s.configHome, "gh"),
		"GROVE_TMUX_SOCKET="+s.socketPath,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"GIT_EDITOR=true",
		"TMPDIR="+s.tmp,
		"TMP="+s.tmp,
		"TEMP="+s.tmp,
		"ZDOTDIR="+s.home,
		"PATH="+s.sandboxPath(),
		"TMUX=",
		"BASH_ENV=",
		"ENV=",
		"CDPATH=",
	)
	if credentials {
		result = overrideEnv(result, "GIT_CONFIG_GLOBAL="+filepath.Join(s.configHome, "gitconfig"))
		return result
	}
	return overrideEnv(result, "GH_TOKEN=", "GITHUB_TOKEN=")
}

func overrideEnv(base []string, kv ...string) []string {
	remove := make(map[string]bool, len(kv))
	for _, entry := range kv {
		if i := strings.IndexByte(entry, '='); i >= 0 {
			remove[entry[:i]] = true
		}
	}
	result := make([]string, 0, len(base)+len(kv))
	for _, entry := range base {
		if i := strings.IndexByte(entry, '='); i >= 0 && remove[entry[:i]] {
			continue
		}
		result = append(result, entry)
	}
	return append(result, kv...)
}

func (s *RealSandbox) String() string {
	return fmt.Sprintf("real sandbox root=%s tmux_socket=%s", s.root, s.socketPath)
}
