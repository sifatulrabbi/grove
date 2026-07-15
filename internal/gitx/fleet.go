package gitx

import (
	"fmt"
	"path/filepath"
)

// MainRepoRootAt resolves the main repository containing dir, including when
// dir is inside a linked worktree or submodule.
func MainRepoRootAt(dir string) (string, error) {
	topLevel, err := run(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	gitDir, err := run(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	commonDir, err := GitCommonDir(dir)
	if err != nil {
		return "", err
	}
	if filepath.Clean(gitDir) == filepath.Clean(commonDir) {
		return filepath.Clean(topLevel), nil
	}
	if filepath.Base(commonDir) == ".git" {
		return filepath.Dir(commonDir), nil
	}

	worktree, err := run(dir, "config", "--get", "core.worktree")
	if err != nil {
		return "", fmt.Errorf("resolve primary worktree from %s: %v", commonDir, err)
	}
	if !filepath.IsAbs(worktree) {
		worktree = filepath.Join(commonDir, worktree)
	}
	return filepath.Clean(worktree), nil
}
