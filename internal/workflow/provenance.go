package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sifatulrabbi/grove/internal/gitx"
)

const provenanceVersion = 1

type BranchDisposition string

const (
	BranchCreated BranchDisposition = "created"
	BranchAdopted BranchDisposition = "adopted"
	BranchUnknown BranchDisposition = "unknown"
)

type worktreeProvenance struct {
	Version     int               `json:"version"`
	Path        string            `json:"path"`
	Title       string            `json:"title"`
	Branch      string            `json:"branch"`
	Disposition BranchDisposition `json:"branch_disposition"`
	SourceRef   string            `json:"source_ref,omitempty"`
}

func provenanceFile(root, worktreeDir string) (string, error) {
	commonDir, err := gitx.GitCommonDir(root)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.Abs(worktreeDir)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(filepath.Clean(canonical)))
	return filepath.Join(commonDir, "grove", "worktrees", hex.EncodeToString(sum[:])+".json"), nil
}

func writeWorktreeProvenance(root, worktreeDir string, p worktreeProvenance) error {
	path, err := provenanceFile(root, worktreeDir)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(worktreeDir)
	if err != nil {
		return err
	}
	p.Version = provenanceVersion
	p.Path = filepath.Clean(abs)
	if p.Disposition != BranchCreated && p.Disposition != BranchAdopted {
		return fmt.Errorf("invalid branch disposition %q", p.Disposition)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".provenance-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(&p); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func readWorktreeProvenance(root, worktreeDir string) (worktreeProvenance, bool, error) {
	path, err := provenanceFile(root, worktreeDir)
	if err != nil {
		return worktreeProvenance{}, false, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return worktreeProvenance{}, false, nil
	}
	if err != nil {
		return worktreeProvenance{}, false, err
	}
	var p worktreeProvenance
	if err := json.Unmarshal(b, &p); err != nil {
		return worktreeProvenance{}, false, fmt.Errorf("invalid Grove worktree provenance %s: %v", path, err)
	}
	abs, err := filepath.Abs(worktreeDir)
	if err != nil {
		return worktreeProvenance{}, false, err
	}
	if p.Version != provenanceVersion || filepath.Clean(p.Path) != filepath.Clean(abs) {
		return worktreeProvenance{}, false, fmt.Errorf("stale Grove worktree provenance %s", path)
	}
	if p.Disposition != BranchCreated && p.Disposition != BranchAdopted {
		return worktreeProvenance{}, false, fmt.Errorf("invalid Grove worktree provenance disposition %q", p.Disposition)
	}
	return p, true, nil
}

func removeWorktreeProvenance(root, worktreeDir string) error {
	path, err := provenanceFile(root, worktreeDir)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
