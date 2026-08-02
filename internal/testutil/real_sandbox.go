package testutil

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// RealSandbox is an isolated environment for integration tests that must use
// the real Git and tmux binaries. It does not replace either dependency with a
// test double. Git operates on repositories below Root, and tmux is routed to
// the dedicated SocketPath server.
type RealSandbox struct {
	Root       string
	Home       string
	ConfigHome string
	Projects   string
	SocketPath string
	tmuxDir    string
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
	s := &RealSandbox{
		Root:       root,
		Home:       filepath.Join(root, "home"),
		ConfigHome: filepath.Join(root, "config"),
		Projects:   filepath.Join(root, "projects"),
		SocketPath: filepath.Join(tmuxDir, "s"),
		tmuxDir:    tmuxDir,
	}
	for _, dir := range []string{s.Home, s.ConfigHome, s.Projects} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("real sandbox: mkdir %s: %v", dir, err)
		}
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("real sandbox requires git")
	}
	t.Cleanup(func() {
		// This is intentionally scoped to the sandbox socket. Never use the
		// default tmux server or a broad kill-server operation in tests.
		cmd := exec.Command("tmux", "-S", s.SocketPath, "kill-server")
		_ = cmd.Run()
		_ = os.RemoveAll(s.tmuxDir)
	})
	return s
}

// Env returns a subprocess environment that isolates Grove and Git from the
// user's HOME, XDG config, global Git config, and default tmux server.
func (s *RealSandbox) Env() []string {
	return overrideEnv(os.Environ(),
		"HOME="+s.Home,
		"XDG_CONFIG_HOME="+s.ConfigHome,
		"GROVE_TMUX_SOCKET="+s.SocketPath,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"TMUX=",
	)
}

// RequireTmux skips a test when the real tmux binary is unavailable.
func (s *RealSandbox) RequireTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("real sandbox requires tmux")
	}
}

// WriteConfig writes the Grove config into the sandbox's XDG config tree.
func (s *RealSandbox) WriteConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(s.ConfigHome, "grove", "config.toml")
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
	return s.RunIn(t, s.Root, binary, args...)
}

// RunIn executes a real binary with an explicitly selected working directory.
func (s *RealSandbox) RunIn(t *testing.T, dir, binary string, args ...string) (stdout, stderr string, runErr error) {
	return s.RunInEnv(t, dir, s.Env(), binary, args...)
}

// RunInEnv executes a real binary with an explicit environment based on the
// sandbox environment. This is used by the opt-in real GitHub suite to pass a
// caller-provided GH_TOKEN without changing the normal local environment.
func (s *RealSandbox) RunInEnv(t *testing.T, dir string, env []string, binary string, args ...string) (stdout, stderr string, runErr error) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	runErr = cmd.Run()
	return out.String(), errb.String(), runErr
}

// Git runs the real Git binary with the sandbox environment.
func (s *RealSandbox) Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	stdout, stderr, err := s.RunIn(t, dir, "git", args...)
	if err != nil {
		t.Fatalf("real sandbox: git %v in %s: %v\nstderr=%s", args, dir, err, stderr)
	}
	return stdout
}

// Tmux runs the real tmux binary against the sandbox's dedicated server.
func (s *RealSandbox) Tmux(t *testing.T, args ...string) string {
	t.Helper()
	cmdArgs := append([]string{"-S", s.SocketPath}, args...)
	stdout, stderr, err := s.RunIn(t, s.Root, "tmux", cmdArgs...)
	if err != nil {
		t.Fatalf("real sandbox: tmux %v: %v\nstderr=%s", args, err, stderr)
	}
	return stdout
}

// InitCommittedRepo creates a real Git repository with a local identity and a
// committed README, suitable for real worktree operations.
func (s *RealSandbox) InitCommittedRepo(t *testing.T, dir string) {
	t.Helper()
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
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("real sandbox: mkdir repo: %v", err)
	}
	s.Git(t, dir, "-c", "init.defaultBranch=main", "init", "-q")
	s.Git(t, dir, "config", "user.email", "grove-real-sandbox@example.com")
	s.Git(t, dir, "config", "user.name", "grove real sandbox")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("real GitHub sandbox\n"), 0o644); err != nil {
		t.Fatalf("real sandbox: seed README: %v", err)
	}
}

// RequireInside verifies that a path remains within this sandbox. It is used
// by destructive cleanup assertions so a test cannot accidentally target a
// user's real repository.
func (s *RealSandbox) RequireInside(t *testing.T, path string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(s.Root)
	if err != nil {
		t.Fatalf("real sandbox: absolute root: %v", err)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("real sandbox: absolute path: %v", err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("real sandbox: path %s escapes root %s", path, root)
	}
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
	return fmt.Sprintf("real sandbox root=%s tmux_socket=%s", s.Root, s.SocketPath)
}
