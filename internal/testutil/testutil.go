// Package testutil provides shared helpers for grove's integration tests. It
// is test-only infrastructure: no production package imports it.
//
// Controlled integration tests (real git repositories, real file trees) run
// under the repo's ./.tmp/ directory rather than the OS temp dir, so fixture
// trees stay visible and reproducible next to the source they exercise. Each
// fixture lives under .tmp/itest-<test name> and is removed on cleanup,
// mirroring the semantics of t.TempDir() but rooted at a caller-chosen path.
package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RepoRoot walks up from the current working directory until it finds the
// module root (identified by go.mod). go test always runs with the working
// directory set to the package under test, so this resolves correctly
// regardless of which package's tests call it.
func RepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("testutil: getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("testutil: could not locate repo root (go.mod) above %s", dir)
		}
		dir = parent
	}
}

// ItestDir creates a fresh, empty directory at .tmp/itest-<sanitized test
// name> under the repo root for a controlled integration test fixture tree,
// and registers a t.Cleanup that removes it afterward. The repo's .tmp/
// directory is created first if absent. Because the directory name is
// derived from t.Name() (which is unique per test/subtest), this is safe to
// use from parallel tests.
func ItestDir(t *testing.T) string {
	t.Helper()
	tmpRoot := filepath.Join(RepoRoot(t), ".tmp")
	if err := os.MkdirAll(tmpRoot, 0o755); err != nil {
		t.Fatalf("testutil: mkdir %s: %v", tmpRoot, err)
	}

	dir := filepath.Join(tmpRoot, "itest-"+sanitize(t.Name()))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("testutil: cleaning stale %s: %v", dir, err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("testutil: mkdir %s: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("testutil: cleanup %s: %v", dir, err)
		}
	})
	return dir
}

// sanitize replaces characters that are awkward in path segments (subtest
// names contain "/" and " ") with "_".
func sanitize(name string) string {
	r := strings.NewReplacer("/", "_", " ", "_")
	return r.Replace(name)
}
