package fsx

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestMatch(t *testing.T) {
	patterns := []string{".env", ".env.*", "CLAUDE.local.md"}

	match := []string{".env", ".env.local", ".env.production", "CLAUDE.local.md"}
	for _, n := range match {
		ok, err := Match(n, patterns)
		if err != nil {
			t.Fatalf("Match(%q) error: %v", n, err)
		}
		if !ok {
			t.Errorf("Match(%q) = false, want true", n)
		}
	}

	noMatch := []string{"env", "README.md", "CLAUDE.md", ".envrc", "config.toml", ".environment"}
	for _, n := range noMatch {
		ok, err := Match(n, patterns)
		if err != nil {
			t.Fatalf("Match(%q) error: %v", n, err)
		}
		if ok {
			t.Errorf("Match(%q) = true, want false", n)
		}
	}
}

func TestMatchInvalidPattern(t *testing.T) {
	if _, err := Match("x", []string{"[bad"}); err == nil {
		t.Fatal("expected error for malformed pattern")
	}
}

func TestCopyMatching(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	// Layout under src.
	writeFile(t, filepath.Join(src, ".env"), "root-env")
	writeFile(t, filepath.Join(src, ".env.local"), "root-env-local")
	writeFile(t, filepath.Join(src, "CLAUDE.local.md"), "notes")
	writeFile(t, filepath.Join(src, "README.md"), "readme")          // no match
	writeFile(t, filepath.Join(src, "sub", "dir", ".env"), "nested") // nested match
	writeFile(t, filepath.Join(src, "node_modules", ".env"), "dep")  // skipped dir
	writeFile(t, filepath.Join(src, ".git", ".env"), "gitdir")       // skipped dir
	writeFile(t, filepath.Join(src, ".planning", ".env"), "planned") // skipped (create_dirs)

	patterns := []string{".env", ".env.*", "CLAUDE.local.md"}
	skip := []string{".git", "node_modules", ".planning", ".tmp"}

	copied, err := CopyMatching(src, dst, patterns, skip)
	if err != nil {
		t.Fatalf("CopyMatching error: %v", err)
	}

	got := append([]string(nil), copied...)
	sort.Strings(got)
	want := []string{".env", ".env.local", "CLAUDE.local.md", filepath.Join("sub", "dir", ".env")}
	sort.Strings(want)
	if !equalStr(got, want) {
		t.Fatalf("copied = %v, want %v", got, want)
	}

	// Files that should exist with correct content, preserving relative paths.
	assertContent(t, filepath.Join(dst, ".env"), "root-env")
	assertContent(t, filepath.Join(dst, ".env.local"), "root-env-local")
	assertContent(t, filepath.Join(dst, "CLAUDE.local.md"), "notes")
	assertContent(t, filepath.Join(dst, "sub", "dir", ".env"), "nested")

	// Files that must NOT be copied.
	for _, p := range []string{
		filepath.Join(dst, "README.md"),
		filepath.Join(dst, "node_modules", ".env"),
		filepath.Join(dst, ".git", ".env"),
		filepath.Join(dst, ".planning", ".env"),
	} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s should not have been copied", p)
		}
	}
}

func TestListMatchingIsReadOnlyAndUsesCopyRules(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, ".env.local"), "secret")
	writeFile(t, filepath.Join(src, "nested", ".env"), "nested")
	writeFile(t, filepath.Join(src, "node_modules", ".env"), "skip")
	got, err := ListMatching(src, []string{".env", ".env.*"}, []string{"node_modules"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".env.local", filepath.Join("nested", ".env")}
	if !equalStr(got, want) {
		t.Fatalf("matches = %v, want %v", got, want)
	}
}

func TestCopyMatchingNeverOverwrites(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	writeFile(t, filepath.Join(src, ".env"), "from-src")
	writeFile(t, filepath.Join(dst, ".env"), "existing")

	copied, err := CopyMatching(src, dst, []string{".env"}, nil)
	if err != nil {
		t.Fatalf("CopyMatching error: %v", err)
	}
	if len(copied) != 0 {
		t.Errorf("copied = %v, want none (existing file must not be overwritten)", copied)
	}
	assertContent(t, filepath.Join(dst, ".env"), "existing")
}

func TestCopyMatchingEmptyPatterns(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	writeFile(t, filepath.Join(src, ".env"), "root-env")

	copied, err := CopyMatching(src, dst, nil, nil)
	if err != nil {
		t.Fatalf("CopyMatching error: %v", err)
	}
	if len(copied) != 0 {
		t.Errorf("copied = %v, want none for empty pattern list", copied)
	}
}

func TestCopyMatchingInvalidPattern(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	writeFile(t, filepath.Join(src, "x"), "content")

	if _, err := CopyMatching(src, dst, []string{"[bad"}, nil); err == nil {
		t.Fatal("CopyMatching error = nil, want error for a malformed pattern")
	}
}

func TestCopyMatchingFollowsSymlinkToFile(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	writeFile(t, filepath.Join(src, "real-env"), "secret")
	if err := os.Symlink(filepath.Join(src, "real-env"), filepath.Join(src, ".env")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	copied, err := CopyMatching(src, dst, []string{".env"}, nil)
	if err != nil {
		t.Fatalf("CopyMatching error: %v", err)
	}
	if len(copied) != 1 || copied[0] != ".env" {
		t.Fatalf("copied = %v, want [.env]", copied)
	}
	// The destination is a plain file with the symlink target's content,
	// i.e. the copy dereferences the symlink rather than reproducing it.
	assertContent(t, filepath.Join(dst, ".env"), "secret")
	info, err := os.Lstat(filepath.Join(dst, ".env"))
	if err != nil {
		t.Fatalf("Lstat: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Errorf("destination .env is a symlink, want a regular file")
	}
}

func TestCopyMatchingUnreadableSourceFileErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission bits are not enforced when running as root")
	}
	src := t.TempDir()
	dst := t.TempDir()
	path := filepath.Join(src, ".env")
	writeFile(t, path, "secret")
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })

	if _, err := CopyMatching(src, dst, []string{".env"}, nil); err == nil {
		t.Fatal("CopyMatching error = nil, want error when the source file is unreadable")
	}
}

func TestCopyMatchingUnreadableDirErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission bits are not enforced when running as root")
	}
	src := t.TempDir()
	dst := t.TempDir()
	blocked := filepath.Join(src, "blocked")
	if err := os.MkdirAll(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(blocked, ".env"), "secret")
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(blocked, 0o755) })

	if _, err := CopyMatching(src, dst, []string{".env"}, nil); err == nil {
		t.Fatal("CopyMatching error = nil, want error when a subdirectory can't be read")
	}
}

func TestCopyFilePreservesPermissions(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	srcPath := filepath.Join(src, ".env")
	dstPath := filepath.Join(dst, ".env")
	// 0600 has no group/other bits, so it round-trips regardless of the
	// process umask (bits outside the umask-safe range are not guaranteed
	// to survive file creation -- see the copyFile permission note below).
	if err := os.WriteFile(srcPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := CopyMatching(src, dst, []string{".env"}, nil); err != nil {
		t.Fatalf("CopyMatching error: %v", err)
	}
	info, err := os.Stat(dstPath)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("copied file mode = %v, want 0600", got)
	}
}

// copyFile is unexported; these call it directly (same package) to hit its
// individual error branches precisely, since CopyMatching's higher-level
// pre-checks (existence, pattern matching) would otherwise short-circuit
// before reaching most of them.
func TestCopyFileErrors(t *testing.T) {
	t.Run("nonexistent source", func(t *testing.T) {
		dir := t.TempDir()
		err := copyFile(filepath.Join(dir, "does-not-exist"), filepath.Join(dir, "dst"))
		if err == nil {
			t.Fatal("copyFile error = nil, want error for a nonexistent source")
		}
	})

	t.Run("existing destination rejected", func(t *testing.T) {
		// copyFile itself (not just CopyMatching's higher-level pre-check)
		// must refuse to clobber an existing destination file.
		src := t.TempDir()
		dst := t.TempDir()
		srcPath := filepath.Join(src, ".env")
		dstPath := filepath.Join(dst, ".env")
		writeFile(t, srcPath, "from-src")
		writeFile(t, dstPath, "pre-existing")

		if err := copyFile(srcPath, dstPath); err == nil {
			t.Fatal("copyFile error = nil, want error when destination already exists")
		}
		assertContent(t, dstPath, "pre-existing")
	})

	t.Run("destination parent cannot be created", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("permission bits are not enforced when running as root")
		}
		src := t.TempDir()
		srcPath := filepath.Join(src, ".env")
		writeFile(t, srcPath, "from-src")

		roDst := t.TempDir()
		if err := os.Chmod(roDst, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(roDst, 0o755) })

		err := copyFile(srcPath, filepath.Join(roDst, "newdir", ".env"))
		if err == nil {
			t.Fatal("copyFile error = nil, want error when the destination directory can't be created")
		}
	})

	t.Run("unreadable source", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("permission bits are not enforced when running as root")
		}
		src := t.TempDir()
		srcPath := filepath.Join(src, ".env")
		writeFile(t, srcPath, "from-src")
		if err := os.Chmod(srcPath, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(srcPath, 0o644) })

		err := copyFile(srcPath, filepath.Join(t.TempDir(), ".env"))
		if err == nil {
			t.Fatal("copyFile error = nil, want error when the source file can't be opened")
		}
	})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if string(b) != want {
		t.Errorf("%s content = %q, want %q", path, string(b), want)
	}
}

func equalStr(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
