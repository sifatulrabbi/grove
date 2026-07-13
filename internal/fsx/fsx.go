// Package fsx provides pattern-based file copying used to seed a new worktree
// with local files (env files, CLAUDE.local.md) from the source repo.
package fsx

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Match reports whether name (a file's base name) matches any of the glob
// patterns. It uses filepath.Match semantics (e.g. ".env.*" matches
// ".env.local").
func Match(name string, patterns []string) (bool, error) {
	for _, pat := range patterns {
		ok, err := filepath.Match(pat, name)
		if err != nil {
			return false, fmt.Errorf("invalid copy pattern %q: %v", pat, err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// ListMatching returns source-relative paths that match patterns without
// modifying the filesystem. Directories in skipDirs are not descended into.
func ListMatching(srcRoot string, patterns, skipDirs []string) ([]string, error) {
	skip := make(map[string]bool, len(skipDirs))
	for _, d := range skipDirs {
		skip[filepath.Base(d)] = true
	}
	var matches []string
	err := filepath.WalkDir(srcRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != srcRoot && skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		ok, err := Match(d.Name(), patterns)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		matches = append(matches, rel)
		return nil
	})
	sort.Strings(matches)
	return matches, err
}

// CopyMatching recursively walks srcRoot and copies every file whose base name
// matches one of patterns into dstRoot, preserving relative paths and file
// modes. Directories whose base name appears in skipDirs (plus the destination
// itself if nested) are not descended into. Existing destination files are
// never overwritten. It returns the relative paths that were copied.
func CopyMatching(srcRoot, dstRoot string, patterns, skipDirs []string) ([]string, error) {
	skip := make(map[string]bool, len(skipDirs))
	for _, d := range skipDirs {
		skip[filepath.Base(d)] = true
	}

	var copied []string
	err := filepath.WalkDir(srcRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != srcRoot && skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}

		ok, err := Match(d.Name(), patterns)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}

		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(dstRoot, rel)

		// Never overwrite an existing file in the destination.
		if _, statErr := os.Stat(dst); statErr == nil {
			return nil
		}
		if err := copyFile(path, dst); err != nil {
			return err
		}
		copied = append(copied, rel)
		return nil
	})
	if err != nil {
		return copied, err
	}
	return copied, nil
}

// copyFile copies a single file, creating parent directories and preserving the
// source file's permission bits.
func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
