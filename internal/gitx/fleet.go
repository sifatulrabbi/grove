package gitx

import "path/filepath"

// MainRepoRootAt resolves the main repository containing dir, including when
// dir is inside a linked worktree.
func MainRepoRootAt(dir string) (string, error) {
	commonDir, err := GitCommonDir(dir)
	if err != nil {
		return "", err
	}
	return filepath.Dir(commonDir), nil
}
